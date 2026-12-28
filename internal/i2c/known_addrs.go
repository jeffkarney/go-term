package i2c

var knownAddresses = map[int][]string{
	0x18: {"MCP9808", "LIS3DH"},
	0x19: {"LSM303DLHC", "LIS3DH"},
	0x1D: {"ADXL345", "MMA8452"},
	0x1E: {"HMC5883L", "LSM303"},
	0x20: {"MCP23017", "PCF8574"},
	0x21: {"MCP23017", "PCF8574"},
	0x23: {"BH1750"},
	0x27: {"PCF8574 LCD Backpack"},
	0x28: {"BNO055", "CAP1188"},
	0x29: {"VL53L0X", "VL53L1X", "TSL2591", "BNO055"},
	0x38: {"AHT10 / AHT20", "PCF8574A"},
	0x39: {"TSL2561", "APDS-9960"},
	0x3C: {"SSD1306 / SH1106 OLED"},
	0x3D: {"SSD1306 OLED (alt)"},
	0x3F: {"PCF8574A LCD Backpack"},
	0x40: {"INA219", "PCA9685", "HTU21D / Si7021"},
	0x41: {"INA219", "PCA9685"},
	0x44: {"SHT3x / SHT4x", "INA219"},
	0x45: {"SHT3x (alt)"},
	0x48: {"ADS1115", "TMP102", "LM75", "PCF8591"},
	0x49: {"ADS1115", "TMP102", "AS7341"},
	0x4A: {"ADS1115", "TMP102"},
	0x4B: {"ADS1115", "TMP102"},
	0x50: {"AT24Cxx EEPROM"},
	0x51: {"AT24Cxx EEPROM", "PCF8563 RTC"},
	0x52: {"AT24Cxx EEPROM", "Wii Nunchuk"},
	0x53: {"ADXL345", "AT24Cxx EEPROM"},
	0x57: {"MAX30102", "AT24C32 EEPROM"},
	0x5A: {"CCS811", "MLX90614", "MPR121"},
	0x5C: {"BH1750 (alt)", "DHT12"},
	0x60: {"Si5351A", "MCP4725", "MPL3115A2"},
	0x61: {"MCP4725 (alt)", "SCD30"},
	0x62: {"MCP4725", "SCD40 / SCD41"},
	0x68: {"DS3231 / DS1307 RTC", "MPU6050 / MPU9250"},
	0x69: {"MPU6050 (alt)", "ICM-20948"},
	0x70: {"PCA9548A Mux", "HT16K33"},
	0x71: {"PCA9548A Mux"},
	0x76: {"BME280 / BMP280", "MS5611", "BME680"},
	0x77: {"BME280 / BMP280 (alt)", "BMP180", "BME680"},
}

// LookupCandidates returns common chip names for a 7-bit I2C address.
func LookupCandidates(addr int) []string {
	cands, ok := knownAddresses[addr]
	if !ok {
		return []string{}
	}
	return append([]string{}, cands...)
}
