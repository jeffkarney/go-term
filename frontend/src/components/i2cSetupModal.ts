import type { I2CSetupRequest, I2CSetupStatus } from '../types';

export interface I2CSetupApplyOutcome {
  ok: boolean;
  cancelled?: boolean;
  message?: string;
}

export interface I2CSetupModalCallbacks {
  onApply: (req: I2CSetupRequest) => Promise<I2CSetupApplyOutcome>;
  onCopyText: (text: string) => void;
}

export class I2CSetupModalComponent {
  readonly el: HTMLDialogElement;
  private readonly statusRow: HTMLElement;
  private readonly modprobeCheck: HTMLInputElement;
  private readonly udevCheck: HTMLInputElement;
  private readonly udevLabelText: HTMLElement;
  private readonly udevScopeBadge: HTMLElement;
  private readonly persistRow: HTMLElement;
  private readonly persistCheck: HTMLInputElement;
  private readonly persistLabelText: HTMLElement;
  private readonly rulePre: HTMLPreElement;
  private readonly cmdPre: HTMLPreElement;
  private readonly nixosSection: HTMLElement;
  private readonly nixosPre: HTMLPreElement;
  private readonly feedbackEl: HTMLElement;
  private readonly notNowBtn: HTMLButtonElement;
  private readonly applyBtn: HTMLButtonElement;
  private readonly cb: I2CSetupModalCallbacks;

  private status: I2CSetupStatus | null = null;
  private busy = false;

  constructor(cb: I2CSetupModalCallbacks) {
    this.cb = cb;

    this.el = document.createElement('dialog');
    this.el.className = 'modal';
    this.el.setAttribute('aria-labelledby', 'i2c-setup-modal-title');
    this.el.setAttribute('closedby', 'any');

    this.el.addEventListener('close', () => {
      this.el.returnValue = '';
      this.busy = false;
      this.syncButtons();
    });

    // Pointer-outside light-dismiss fallback for engines without closedBy.
    if (!('closedBy' in HTMLDialogElement.prototype)) {
      let pressedOutside = false;
      const outside = (e: PointerEvent) => {
        const r = this.el.getBoundingClientRect();
        return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
      };
      this.el.addEventListener('pointerdown', (e) => {
        pressedOutside = outside(e);
      });
      this.el.addEventListener('pointerup', (e) => {
        if (!this.busy && pressedOutside && outside(e)) this.el.close();
      });
    }

    const header = document.createElement('div');
    header.className = 'modal-header';
    const title = document.createElement('h1');
    title.id = 'i2c-setup-modal-title';
    title.textContent = 'I2C Access & Kernel Module Setup';
    const closeTop = document.createElement('button');
    closeTop.type = 'button';
    closeTop.className = 'btn sm';
    closeTop.textContent = 'Close';
    closeTop.setAttribute('aria-label', 'Close I2C setup dialog');
    closeTop.addEventListener('click', () => {
      if (!this.busy) this.el.close();
    });
    header.append(title, closeTop);

    const body = document.createElement('div');
    body.className = 'modal-body scroller';

    // 1. System I2C Status
    const statusSec = this.makeSection('System I2C Status');
    this.statusRow = document.createElement('div');
    this.statusRow.className = 'modal-status-row';
    statusSec.append(this.statusRow);

    // 2. Requested Actions
    const actionsSec = this.makeSection('Requested Actions');
    const note = document.createElement('p');
    note.className = 'fw-notes';
    note.style.margin = '0';
    note.textContent = 'go-term will ask PolicyKit (pkexec) for administrator permission only after you click Authorize & Apply.';

    const checkList = document.createElement('div');
    checkList.className = 'modal-check-list';

    const modRow = document.createElement('label');
    modRow.className = 'check-label';
    this.modprobeCheck = document.createElement('input');
    this.modprobeCheck.type = 'checkbox';
    this.modprobeCheck.addEventListener('change', () => {
      this.updateCommandPreview();
      this.syncButtons();
    });
    const modText = document.createElement('span');
    modText.textContent = 'Load i2c-dev kernel module (modprobe i2c-dev)';
    modRow.append(this.modprobeCheck, modText);

    const udevRow = document.createElement('label');
    udevRow.className = 'check-label';
    this.udevCheck = document.createElement('input');
    this.udevCheck.type = 'checkbox';
    this.udevCheck.addEventListener('change', () => {
      this.updateCommandPreview();
      this.syncButtons();
    });
    this.udevLabelText = document.createElement('span');
    this.udevScopeBadge = document.createElement('span');
    this.udevScopeBadge.className = 'fw-badge missing';
    this.udevScopeBadge.hidden = true;
    udevRow.append(this.udevCheck, this.udevLabelText, this.udevScopeBadge);

    this.persistRow = document.createElement('label');
    this.persistRow.className = 'check-label';
    this.persistCheck = document.createElement('input');
    this.persistCheck.type = 'checkbox';
    this.persistCheck.addEventListener('change', () => {
      this.updateCommandPreview();
      this.syncButtons();
    });
    this.persistLabelText = document.createElement('span');
    this.persistRow.append(this.persistCheck, this.persistLabelText);

    checkList.append(modRow, udevRow, this.persistRow);
    actionsSec.append(note, checkList);

    // 3. Rule & Command Preview
    const previewSec = this.makeSection('udev Rule & Command Preview');

    const ruleHdr = document.createElement('div');
    ruleHdr.className = 'code-preview-header';
    const ruleLbl = document.createElement('span');
    ruleLbl.className = 'field-label';
    ruleLbl.textContent = 'udev rule';
    const copyRuleBtn = document.createElement('button');
    copyRuleBtn.type = 'button';
    copyRuleBtn.className = 'btn sm';
    copyRuleBtn.textContent = 'Copy Rule';
    copyRuleBtn.addEventListener('click', () => {
      if (this.status?.ruleContent) this.cb.onCopyText(this.status.ruleContent);
    });
    ruleHdr.append(ruleLbl, copyRuleBtn);

    this.rulePre = document.createElement('pre');
    this.rulePre.className = 'code-preview';

    const cmdHdr = document.createElement('div');
    cmdHdr.className = 'code-preview-header';
    const cmdLbl = document.createElement('span');
    cmdLbl.className = 'field-label';
    cmdLbl.textContent = 'Commands to run';
    const copyCmdBtn = document.createElement('button');
    copyCmdBtn.type = 'button';
    copyCmdBtn.className = 'btn sm';
    copyCmdBtn.textContent = 'Copy Command';
    copyCmdBtn.addEventListener('click', () => {
      if (this.cmdPre.textContent) this.cb.onCopyText(this.cmdPre.textContent);
    });
    cmdHdr.append(cmdLbl, copyCmdBtn);

    this.cmdPre = document.createElement('pre');
    this.cmdPre.className = 'code-preview';

    previewSec.append(ruleHdr, this.rulePre, cmdHdr, this.cmdPre);

    // 4. Permanent NixOS Configuration
    this.nixosSection = this.makeSection('Permanent NixOS Configuration');
    const nixHdr = document.createElement('div');
    nixHdr.className = 'code-preview-header';
    const nixNote = document.createElement('span');
    nixNote.className = 'fw-notes';
    nixNote.textContent = '/etc/udev/rules.d is read-only; the runtime rule applies immediately until reboot. Add this to configuration.nix to make it permanent:';
    const copyNixBtn = document.createElement('button');
    copyNixBtn.type = 'button';
    copyNixBtn.className = 'btn sm';
    copyNixBtn.textContent = 'Copy NixOS Config';
    copyNixBtn.addEventListener('click', () => {
      if (this.status?.nixOSSnippet) this.cb.onCopyText(this.status.nixOSSnippet);
    });
    nixHdr.append(nixNote, copyNixBtn);

    this.nixosPre = document.createElement('pre');
    this.nixosPre.className = 'code-preview';
    this.nixosSection.append(nixHdr, this.nixosPre);

    // 5. Inline Feedback
    this.feedbackEl = document.createElement('div');
    this.feedbackEl.className = 'modal-inline-msg';
    this.feedbackEl.hidden = true;

    body.append(statusSec, actionsSec, previewSec, this.nixosSection, this.feedbackEl);

    const footer = document.createElement('div');
    footer.className = 'modal-footer';

    this.notNowBtn = document.createElement('button');
    this.notNowBtn.type = 'button';
    this.notNowBtn.className = 'btn';
    this.notNowBtn.textContent = 'Not Now';
    this.notNowBtn.autofocus = true;
    this.notNowBtn.addEventListener('click', () => {
      if (!this.busy) this.el.close();
    });

    this.applyBtn = document.createElement('button');
    this.applyBtn.type = 'button';
    this.applyBtn.className = 'btn primary';
    this.applyBtn.textContent = 'Authorize & Apply (pkexec)';
    this.applyBtn.addEventListener('click', () => void this.handleApply());

    footer.append(this.notNowBtn, this.applyBtn);
    this.el.append(header, body, footer);
  }

  private makeSection(heading: string): HTMLElement {
    const sec = document.createElement('div');
    sec.className = 'modal-section';
    const h2 = document.createElement('h2');
    h2.textContent = heading;
    sec.append(h2);
    return sec;
  }

  private makeBadge(text: string, ok: boolean): HTMLElement {
    const b = document.createElement('span');
    b.className = ok ? 'fw-badge ok' : 'fw-badge missing';
    b.textContent = text;
    return b;
  }

  open(status: I2CSetupStatus, focusModprobeOnly = false): void {
    this.status = status;
    this.busy = false;
    this.setFeedback('', 'neutral');

    // Status badges
    this.statusRow.textContent = '';
    this.statusRow.append(
      this.makeBadge(`i2c-dev: ${status.moduleLoaded ? 'Loaded' : 'Not loaded'}`, status.moduleLoaded)
    );
    const userLabel = status.currentUser || 'current user';
    if (!status.hasAnyDevNode) {
      this.statusRow.append(this.makeBadge('/dev/i2c-*: Device nodes missing', false));
    } else if (status.allAccessible) {
      this.statusRow.append(this.makeBadge('/dev/i2c-*: Accessible', true));
    } else if (status.anyAccessible) {
      this.statusRow.append(this.makeBadge(`/dev/i2c-*: Partial access (${userLabel})`, false));
    } else {
      this.statusRow.append(this.makeBadge(`/dev/i2c-*: Permission denied (${userLabel})`, false));
    }
    this.statusRow.append(
      this.makeBadge(`pkexec: ${status.hasPkexec ? 'Available' : 'Not found'}`, status.hasPkexec)
    );

    // Pre-check requested actions
    if (focusModprobeOnly) {
      this.modprobeCheck.checked = true;
      this.udevCheck.checked = false;
      this.persistCheck.checked = false;
    } else {
      this.modprobeCheck.checked = status.needsModprobe;
      this.udevCheck.checked = status.needsPermissions || status.needsModprobe;
      this.persistCheck.checked = status.etcModulesLoadWritable && status.needsModprobe;
    }

    this.udevLabelText.textContent = `Install udev rule & grant access now (${status.targetRulesPath})`;
    if (!status.etcUdevWritable) {
      this.udevScopeBadge.hidden = false;
      this.udevScopeBadge.textContent = 'runtime — until reboot';
    } else {
      this.udevScopeBadge.hidden = true;
    }

    const showPersist = !status.isNixOS && status.etcModulesLoadWritable;
    this.persistRow.hidden = !showPersist;
    this.persistLabelText.textContent = `Load i2c-dev automatically on boot (${status.modulesLoadPath})`;

    this.rulePre.textContent = status.ruleContent;

    const showNix = Boolean((status.isNixOS || !status.etcUdevWritable) && status.nixOSSnippet);
    this.nixosSection.hidden = !showNix;
    this.nixosPre.textContent = status.nixOSSnippet || '';

    if (!status.hasPkexec) {
      this.setFeedback('pkexec was not found on PATH. Install PolicyKit or copy and run the commands above manually.', 'err');
    }

    this.updateCommandPreview();
    this.syncButtons();
    if (!this.el.open) {
      this.el.showModal();
    }
    this.notNowBtn.focus();
  }

  private currentRequest(): I2CSetupRequest {
    return {
      loadModule: this.modprobeCheck.checked,
      installUdevRule: this.udevCheck.checked,
      persistModule: !this.persistRow.hidden && this.persistCheck.checked,
    };
  }

  private updateCommandPreview(): void {
    const st = this.status;
    if (!st) {
      this.cmdPre.textContent = '';
      return;
    }
    const req = this.currentRequest();
    const prefix = st.hasPkexec ? 'pkexec' : 'sudo';
    if (!req.loadModule && !req.installUdevRule && !req.persistModule) {
      this.cmdPre.textContent = '# Select at least one action above';
      return;
    }
    if (req.loadModule && !req.installUdevRule && !req.persistModule) {
      this.cmdPre.textContent = `${prefix} modprobe i2c-dev`;
      return;
    }
    const lines: string[] = [];
    if (req.installUdevRule) {
      const idx = st.targetRulesPath.lastIndexOf('/');
      const dir = idx > 0 ? st.targetRulesPath.slice(0, idx) : '/run/udev/rules.d';
      lines.push(`mkdir -p ${dir}`);
      lines.push(`install 0644 ${st.targetRulesPath}`);
      lines.push('udevadm control --reload-rules');
    }
    if (req.loadModule) {
      lines.push('modprobe i2c-dev');
    }
    if (req.installUdevRule) {
      lines.push('udevadm trigger --subsystem-match=i2c-dev');
      if (st.currentUser && /^[a-z_][a-z0-9_.-]{0,63}$/.test(st.currentUser)) {
        lines.push(`setfacl -m u:${st.currentUser}:rw /dev/i2c-*`);
      }
    }
    if (req.persistModule) {
      lines.push(`write 'i2c-dev' -> ${st.modulesLoadPath}`);
    }
    this.cmdPre.textContent = `${prefix} sh -e -c '\n  ${lines.join('\n  ')}\n'`;
  }

  private syncButtons(): void {
    const req = this.currentRequest();
    const anySelected = req.loadModule || req.installUdevRule || req.persistModule;
    this.notNowBtn.disabled = this.busy;
    this.modprobeCheck.disabled = this.busy;
    this.udevCheck.disabled = this.busy;
    this.persistCheck.disabled = this.busy;
    this.applyBtn.disabled = this.busy || !this.status?.hasPkexec || !anySelected;
    this.applyBtn.textContent = this.busy ? 'Authorizing…' : 'Authorize & Apply (pkexec)';
  }

  private setFeedback(msg: string, tone: 'neutral' | 'err'): void {
    if (!msg) {
      this.feedbackEl.hidden = true;
      this.feedbackEl.textContent = '';
      this.feedbackEl.className = 'modal-inline-msg';
      return;
    }
    this.feedbackEl.hidden = false;
    this.feedbackEl.textContent = msg;
    this.feedbackEl.className = tone === 'err' ? 'modal-inline-msg err' : 'modal-inline-msg';
  }

  private async handleApply(): Promise<void> {
    if (this.busy || !this.status?.hasPkexec) return;
    const req = this.currentRequest();
    if (!req.loadModule && !req.installUdevRule && !req.persistModule) return;

    this.busy = true;
    this.setFeedback('', 'neutral');
    this.syncButtons();
    try {
      const outcome = await this.cb.onApply(req);
      if (outcome.ok) {
        this.busy = false;
        this.el.close();
        return;
      }
      this.setFeedback(outcome.message || 'Setup was not applied.', outcome.cancelled ? 'neutral' : 'err');
    } catch (err) {
      this.setFeedback(String(err), 'err');
    } finally {
      this.busy = false;
      this.syncButtons();
    }
  }
}
