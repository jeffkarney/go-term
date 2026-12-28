package parser

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Format identifies a structured serial data format.
type Format string

const (
	FormatAuto       Format = "auto"
	FormatCSV        Format = "csv"
	FormatTSV        Format = "tsv"
	FormatSemicolon  Format = "semicolon"
	FormatPipe       Format = "pipe"
	FormatWhitespace Format = "whitespace"
	FormatCustom     Format = "custom"
	FormatJSON       Format = "json"
	FormatKV         Format = "kv"
)

// Config configures StreamParser behavior.
type Config struct {
	Format           Format   `json:"format"`
	CustomDelimiter  string   `json:"customDelimiter"`
	LinePrefixFilter string   `json:"linePrefixFilter"`
	HasHeader        bool     `json:"hasHeader"`
	CustomHeaders    []string `json:"customHeaders"`
}

// DataPoint represents one parsed numeric sample with preserved series ordering.
type DataPoint struct {
	Index          int64              `json:"index"`
	TimestampMs    int64              `json:"timestampMs"`
	Values         map[string]float64 `json:"values"`
	Order          []string           `json:"order"`
	Raw            string             `json:"raw"`
	DetectedFormat Format             `json:"detectedFormat"`
}

var (
	ansiRegex  = regexp.MustCompile(`\x1b(?:\[[0-9;?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\)|[@-Z\\-_])`)
	unitSuffix = regexp.MustCompile(`^(?:°?[CFK]|(?:k|M|G|m|u|n)?(?:Hz|[VAWs])|dBm|dB|ppb|ppm|%|hPa|Pa|mm|cm|m|kg|g|rpm|deg)?$`)
	kvTokenRe  = regexp.MustCompile(`([A-Za-z_][A-Za-z0-9_.\-/]*)\s*([=:])\s*([-+]?(?:\d+\.?\d*|\.\d+)(?:[eE][-+]?\d+)?)(°?[A-Za-z%Ω/]*)`)
)

// StripANSI removes ANSI escape sequences from s.
func StripANSI(s string) string {
	if !strings.ContainsRune(s, '\x1b') {
		return s
	}
	return ansiRegex.ReplaceAllString(s, "")
}

// StreamParser incrementally converts raw byte chunks into numeric DataPoints.
type StreamParser struct {
	cfg            Config
	partial        string
	lastWasCR      bool
	nextIndex      int64
	headers        []string
	pendingHeaders []string
	detectedDelim  Format
	delimLocked    bool
}

// NewStreamParser returns a new stateful StreamParser.
func NewStreamParser(cfg Config) *StreamParser {
	if cfg.Format == "" {
		cfg.Format = FormatAuto
	}
	sp := &StreamParser{cfg: cfg}
	if len(cfg.CustomHeaders) > 0 {
		sp.headers = append([]string{}, cfg.CustomHeaders...)
	}
	return sp
}

// Configure updates parser settings and resets header/autodetect state.
func (sp *StreamParser) Configure(cfg Config) {
	if cfg.Format == "" {
		cfg.Format = FormatAuto
	}
	sp.cfg = cfg
	sp.Reset()
}

// Reset clears buffered partial lines, sample counter, and detected headers.
func (sp *StreamParser) Reset() {
	sp.partial = ""
	sp.lastWasCR = false
	sp.nextIndex = 0
	sp.headers = nil
	sp.pendingHeaders = nil
	sp.detectedDelim = ""
	sp.delimLocked = false
	if len(sp.cfg.CustomHeaders) > 0 {
		sp.headers = append([]string{}, sp.cfg.CustomHeaders...)
	}
}

// Feed ingests a raw byte chunk and returns any completed DataPoints.
func (sp *StreamParser) Feed(chunk []byte, tsMs int64) []DataPoint {
	if len(chunk) == 0 {
		return nil
	}
	if tsMs <= 0 {
		tsMs = time.Now().UnixMilli()
	}

	var out []DataPoint
	for _, b := range chunk {
		if sp.lastWasCR {
			sp.lastWasCR = false
			if b == '\n' {
				continue
			}
		}
		if b == '\r' {
			sp.lastWasCR = true
			if pt, ok := sp.processLine(sp.partial, tsMs); ok {
				out = append(out, pt)
			}
			sp.partial = ""
			continue
		}
		if b == '\n' {
			if pt, ok := sp.processLine(sp.partial, tsMs); ok {
				out = append(out, pt)
			}
			sp.partial = ""
			continue
		}
		// Prevent runaway memory on malformed streams without line breaks.
		if len(sp.partial) < 64*1024 {
			sp.partial += string(b)
		}
	}
	return out
}

// Flush parses any trailing partial line remaining in the buffer.
func (sp *StreamParser) Flush(tsMs int64) []DataPoint {
	if sp.partial == "" {
		return nil
	}
	if tsMs <= 0 {
		tsMs = time.Now().UnixMilli()
	}
	line := sp.partial
	sp.partial = ""
	if pt, ok := sp.processLine(line, tsMs); ok {
		return []DataPoint{pt}
	}
	return nil
}

// ParseLine parses a single complete line without altering partial chunk buffering.
func (sp *StreamParser) ParseLine(raw string, tsMs int64) (DataPoint, bool) {
	if tsMs <= 0 {
		tsMs = time.Now().UnixMilli()
	}
	return sp.processLine(raw, tsMs)
}

func (sp *StreamParser) processLine(raw string, tsMs int64) (DataPoint, bool) {
	cleaned := strings.TrimSpace(StripANSI(raw))
	if cleaned == "" {
		return DataPoint{}, false
	}

	if sp.cfg.LinePrefixFilter != "" {
		if !strings.HasPrefix(cleaned, sp.cfg.LinePrefixFilter) {
			return DataPoint{}, false
		}
		cleaned = strings.TrimSpace(strings.TrimPrefix(cleaned, sp.cfg.LinePrefixFilter))
		if cleaned == "" {
			return DataPoint{}, false
		}
	}

	switch sp.cfg.Format {
	case FormatJSON:
		return sp.parseJSONLine(cleaned, raw, tsMs)
	case FormatKV:
		return sp.parseKVLine(cleaned, raw, tsMs)
	case FormatCSV, FormatTSV, FormatSemicolon, FormatPipe, FormatWhitespace, FormatCustom:
		return sp.parseDelimitedLine(cleaned, raw, tsMs, sp.cfg.Format)
	default: // FormatAuto
		return sp.parseAutoLine(cleaned, raw, tsMs)
	}
}

func (sp *StreamParser) parseAutoLine(cleaned, raw string, tsMs int64) (DataPoint, bool) {
	// 1. JSON / NDJSON
	if strings.HasPrefix(cleaned, "{") || strings.HasPrefix(cleaned, "[") {
		if pt, ok := sp.parseJSONLine(cleaned, raw, tsMs); ok {
			return pt, true
		}
	}

	// 2. Key=Value / Key:Value
	if pt, ok := sp.parseKVLine(cleaned, raw, tsMs); ok {
		return pt, true
	}

	// 3. Previously detected delimiter if locked.
	if sp.delimLocked && sp.detectedDelim != "" {
		if pt, ok := sp.parseDelimitedLine(cleaned, raw, tsMs, sp.detectedDelim); ok {
			return pt, true
		}
		// Allow header replacement if a brand new header appears in auto mode.
		if sp.cfg.HasHeader && len(sp.pendingHeaders) > 0 {
			return DataPoint{}, false
		}
	}

	// 4. Probe delimiters preferring explicit punctuation over whitespace.
	candidates := []Format{FormatCSV, FormatTSV, FormatSemicolon, FormatPipe, FormatWhitespace}
	for _, f := range candidates {
		fields, ok := splitFields(cleaned, f, "")
		if !ok || len(fields) < 2 {
			continue
		}
		if hasNumericField(fields) {
			if pt, ok := sp.parseDelimitedFields(fields, raw, tsMs, f); ok {
				sp.detectedDelim = f
				sp.delimLocked = true
				return pt, true
			}
		} else if sp.cfg.HasHeader && looksLikeHeaderRow(fields) && f != FormatWhitespace {
			// Save candidate header without emitting a point yet.
			sp.pendingHeaders = cleanHeaders(fields)
			sp.detectedDelim = f
			return DataPoint{}, false
		}
	}

	// Handle single-column whitespace-free numbers? Only if a single explicit number is sent.
	// Wait: skip bare numbers inside arbitrary prose unless they are purely numeric.
	if v, ok := parseNumberStrict(cleaned); ok {
		name := "ch1"
		if len(sp.headers) > 0 {
			name = sp.headers[0]
		}
		return sp.makePoint(tsMs, raw, FormatWhitespace, []string{name}, map[string]float64{name: v}), true
	}

	// If whitespace header row appeared (e.g., "time temp volt").
	if sp.cfg.HasHeader && !sp.delimLocked {
		fields := strings.Fields(cleaned)
		if len(fields) >= 2 && looksLikeHeaderRow(fields) && !looksLikeProse(fields) {
			sp.pendingHeaders = cleanHeaders(fields)
			sp.detectedDelim = FormatWhitespace
		}
	}

	return DataPoint{}, false
}

func (sp *StreamParser) parseJSONLine(cleaned, raw string, tsMs int64) (DataPoint, bool) {
	dec := json.NewDecoder(bytes.NewBufferString(cleaned))
	dec.UseNumber()

	values := make(map[string]float64)
	var order []string
	objCount := 0

	for {
		var node any
		err := dec.Decode(&node)
		if err == io.EOF {
			break
		}
		if err != nil {
			if objCount == 0 {
				return DataPoint{}, false
			}
			break
		}
		objCount++
		prefix := ""
		if objCount > 1 {
			prefix = fmt.Sprintf("msg%d", objCount)
		}
		flattenJSON(prefix, node, values, &order)
	}

	if len(order) == 0 {
		return DataPoint{}, false
	}
	return sp.makePoint(tsMs, raw, FormatJSON, order, values), true
}

func flattenJSON(prefix string, node any, values map[string]float64, order *[]string) {
	switch v := node.(type) {
	case json.Number:
		if f, err := v.Float64(); err == nil && isFinite(f) {
			key := prefix
			if key == "" {
				key = "value"
			}
			if _, exists := values[key]; !exists {
				*order = append(*order, key)
			}
			values[key] = f
		}
	case float64:
		if isFinite(v) {
			key := prefix
			if key == "" {
				key = "value"
			}
			if _, exists := values[key]; !exists {
				*order = append(*order, key)
			}
			values[key] = v
		}
	case bool:
		key := prefix
		if key == "" {
			key = "flag"
		}
		num := 0.0
		if v {
			num = 1.0
		}
		if _, exists := values[key]; !exists {
			*order = append(*order, key)
		}
		values[key] = num
	case map[string]any:
		// Preserve deterministic traversal using original JSON keys? json.Decoder decodes to map.
		// Collect and sort keys for stable series ordering across frames.
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sortStrings(keys)
		for _, k := range keys {
			child := k
			if prefix != "" {
				child = prefix + "." + k
			}
			flattenJSON(child, v[k], values, order)
		}
	case []any:
		for i, elem := range v {
			child := fmt.Sprintf("[%d]", i)
			if prefix != "" {
				child = fmt.Sprintf("%s[%d]", prefix, i)
			}
			flattenJSON(child, elem, values, order)
		}
	}
}

func sortStrings(ss []string) {
	// Insertion sort is tiny and avoids extra imports for small JSON object key sets.
	for i := 1; i < len(ss); i++ {
		cur := ss[i]
		j := i - 1
		for j >= 0 && ss[j] > cur {
			ss[j+1] = ss[j]
			j--
		}
		ss[j+1] = cur
	}
}

func (sp *StreamParser) parseKVLine(cleaned, raw string, tsMs int64) (DataPoint, bool) {
	// Do not confuse JSON with key:value.
	if strings.HasPrefix(cleaned, "{") || strings.HasPrefix(cleaned, "[") {
		return DataPoint{}, false
	}

	matches := kvTokenRe.FindAllStringSubmatchIndex(cleaned, -1)
	if len(matches) == 0 {
		return DataPoint{}, false
	}

	values := make(map[string]float64)
	var order []string
	for _, idx := range matches {
		key := cleaned[idx[2]:idx[3]]
		sep := cleaned[idx[4]:idx[5]]
		numStr := cleaned[idx[6]:idx[7]]
		unit := cleaned[idx[8]:idx[9]]

		// Guard against timestamps like "T12:34:56" or URLs like "http:" or prose.
		if idx[0] > 0 {
			prev := cleaned[idx[0]-1]
			if !strings.ContainsRune(" \t,;|()[]", rune(prev)) {
				continue
			}
		}
		if sep == ":" && idx[9] < len(cleaned) {
			next := cleaned[idx[9]]
			if next == ':' || next == '/' || (unicode.IsDigit(rune(next)) && unit == "") {
				continue
			}
		}
		if unit != "" && !unitSuffix.MatchString(unit) {
			continue
		}
		f, err := strconv.ParseFloat(numStr, 64)
		if err != nil || !isFinite(f) {
			continue
		}
		if _, exists := values[key]; !exists {
			order = append(order, key)
		}
		values[key] = f
	}

	if len(order) == 0 {
		return DataPoint{}, false
	}
	return sp.makePoint(tsMs, raw, FormatKV, order, values), true
}

func (sp *StreamParser) parseDelimitedLine(cleaned, raw string, tsMs int64, format Format) (DataPoint, bool) {
	fields, ok := splitFields(cleaned, format, sp.cfg.CustomDelimiter)
	if !ok || len(fields) == 0 {
		return DataPoint{}, false
	}
	return sp.parseDelimitedFields(fields, raw, tsMs, format)
}

func (sp *StreamParser) parseDelimitedFields(fields []string, raw string, tsMs int64, format Format) (DataPoint, bool) {
	if !hasNumericField(fields) {
		if sp.cfg.HasHeader && len(sp.cfg.CustomHeaders) == 0 && len(fields) >= 1 && looksLikeHeaderRow(fields) {
			sp.pendingHeaders = cleanHeaders(fields)
		}
		return DataPoint{}, false
	}

	// Commit pending header if column count matches.
	if len(sp.pendingHeaders) > 0 && len(sp.pendingHeaders) == len(fields) {
		sp.headers = append([]string{}, sp.pendingHeaders...)
		sp.pendingHeaders = nil
	} else if len(sp.pendingHeaders) > 0 && len(fields) > 0 && len(sp.pendingHeaders) != len(fields) {
		// Discard mismatched header.
		sp.pendingHeaders = nil
	}

	values := make(map[string]float64, len(fields))
	order := make([]string, 0, len(fields))
	for i, field := range fields {
		v, ok := parseNumberStrict(field)
		if !ok {
			continue
		}
		name := fmt.Sprintf("ch%d", i+1)
		if i < len(sp.headers) && sp.headers[i] != "" {
			name = sp.headers[i]
		}
		// Ensure uniqueness if duplicate header names appear.
		if _, exists := values[name]; exists {
			name = fmt.Sprintf("%s_%d", name, i+1)
		}
		values[name] = v
		order = append(order, name)
	}

	if len(order) == 0 {
		return DataPoint{}, false
	}
	return sp.makePoint(tsMs, raw, format, order, values), true
}

func (sp *StreamParser) makePoint(tsMs int64, raw string, format Format, order []string, values map[string]float64) DataPoint {
	idx := sp.nextIndex
	sp.nextIndex++
	return DataPoint{
		Index:          idx,
		TimestampMs:    tsMs,
		Values:         values,
		Order:          order,
		Raw:            raw,
		DetectedFormat: format,
	}
}

func splitFields(line string, format Format, customDelim string) ([]string, bool) {
	switch format {
	case FormatCSV:
		return splitSingleRuneCSV(line, ',')
	case FormatTSV:
		return splitSingleRuneCSV(line, '\t')
	case FormatSemicolon:
		return splitSingleRuneCSV(line, ';')
	case FormatPipe:
		return splitSingleRuneCSV(line, '|')
	case FormatWhitespace:
		return strings.Fields(line), true
	case FormatCustom:
		if customDelim == "" {
			return splitSingleRuneCSV(line, ',')
		}
		runes := []rune(customDelim)
		if len(runes) == 1 {
			return splitSingleRuneCSV(line, runes[0])
		}
		parts := strings.Split(line, customDelim)
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		return parts, len(parts) > 0
	default:
		return nil, false
	}
}

func splitSingleRuneCSV(line string, sep rune) ([]string, bool) {
	if !strings.ContainsRune(line, sep) {
		return nil, false
	}
	r := csv.NewReader(strings.NewReader(line))
	r.Comma = sep
	r.LazyQuotes = true
	r.TrimLeadingSpace = true
	rec, err := r.Read()
	if err != nil {
		return nil, false
	}
	for i := range rec {
		rec[i] = strings.TrimSpace(rec[i])
	}
	return rec, true
}

func parseNumberStrict(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	// Reject NaN/Inf tokens commonly found as prose words.
	lower := strings.ToLower(s)
	if lower == "nan" || lower == "inf" || lower == "+inf" || lower == "-inf" || lower == "infinity" {
		return 0, false
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || !isFinite(f) {
		return 0, false
	}
	return f, true
}

func isFinite(f float64) bool {
	return !math.IsNaN(f) && !math.IsInf(f, 0)
}

func hasNumericField(fields []string) bool {
	for _, f := range fields {
		if _, ok := parseNumberStrict(f); ok {
			return true
		}
	}
	return false
}

func looksLikeHeaderRow(fields []string) bool {
	if len(fields) == 0 {
		return false
	}
	hasAlpha := false
	for _, f := range fields {
		f = strings.TrimSpace(f)
		if f == "" || len(f) > 48 {
			return false
		}
		if _, ok := parseNumberStrict(f); ok {
			return false
		}
		for _, r := range f {
			if unicode.IsLetter(r) {
				hasAlpha = true
				break
			}
		}
		// Reject fields containing sentence punctuation.
		if strings.ContainsAny(f, "!?=;{}") {
			return false
		}
	}
	return hasAlpha
}

func looksLikeProse(fields []string) bool {
	if len(fields) > 8 {
		return false
	}
	for _, f := range fields {
		if strings.HasSuffix(f, ":") || strings.HasSuffix(f, ".") {
			return true
		}
	}
	return false
}

func cleanHeaders(fields []string) []string {
	out := make([]string, len(fields))
	for i, f := range fields {
		name := strings.TrimSpace(f)
		if name == "" {
			name = fmt.Sprintf("ch%d", i+1)
		}
		out[i] = name
	}
	return out
}
