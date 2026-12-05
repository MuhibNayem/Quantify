// Detects USB / Bluetooth barcode scanners in "keyboard wedge" mode: they type
// the code much faster than a person and finish with Enter (or Tab).
//
// listenForScans() watches keystrokes on the whole window. A burst counts as a
// scan when it has at least `minLength` characters, each arriving within
// `maxGapMs` of the previous one, and ends with Enter/Tab or a short pause.

export interface WedgeOptions {
	onscan: (code: string) => void;
	minLength?: number;
	maxGapMs?: number;
	/** Also capture while the user is focused in a text field (default: only outside fields). */
	captureInInputs?: boolean;
	/** Return false to ignore scans right now (e.g. while a dialog is open). */
	enabled?: () => boolean;
}

function isEditable(el: EventTarget | null): el is HTMLElement {
	if (!(el instanceof HTMLElement)) return false;
	if (el.isContentEditable) return true;
	if (el instanceof HTMLTextAreaElement) return true;
	if (el instanceof HTMLInputElement) {
		return !['checkbox', 'radio', 'button', 'submit', 'range', 'color', 'file'].includes(el.type);
	}
	return el instanceof HTMLSelectElement;
}


/**
 * The character a scanner meant, from the physical key (layout-independent).
 * Scanners are usually programmed for a US keyboard; on AZERTY, QWERTZ and
 * other layouts the same keystrokes produce different characters (e.g. "&é\"'("
 * instead of "12345"). e.code names the physical key, so we can recover it.
 */
export function physicalChar(e: KeyboardEvent): string | null {
	const m = e.code.match(/^(?:Digit|Numpad)(\d)$/);
	if (m) return m[1];
	const k = e.code.match(/^Key([A-Z])$/);
	if (k) return e.shiftKey ? k[1] : k[1].toLowerCase();
	const map: Record<string, string> = { Minus: '-', Period: '.', Slash: '/', Space: ' ', NumpadDecimal: '.', NumpadSubtract: '-' };
	return map[e.code] ?? null;
}

/** Pick between what the layout typed and what the physical keys say. */
export function chooseScan(typed: string, physical: string): string {
	if (!physical || typed === physical) return typed;
	const typedDigits = (typed.match(/\d/g) ?? []).length;
	const physDigits = (physical.match(/\d/g) ?? []).length;
	// Digit-heavy codes (EAN/UPC/GTIN) that came through as symbols: trust the keys.
	if (physDigits >= physical.length * 0.8 && typedDigits < physDigits) return physical;
	return typed;
}

export function listenForScans(opts: WedgeOptions): () => void {
	const minLength = opts.minLength ?? 6;
	const maxGap = opts.maxGapMs ?? 35;
	let buffer = '';
	let physical = '';
	let last = 0;
	let startedIn: HTMLElement | null = null;
	let timer: ReturnType<typeof setTimeout> | null = null;

	const reset = () => {
		buffer = '';
		physical = '';
		startedIn = null;
		if (timer) clearTimeout(timer);
		timer = null;
	};

	const emit = () => {
		const typed = buffer;
		const code = chooseScan(buffer, physical);
		const target = startedIn;
		reset();
		if (code.length < minLength) return;
		// The scanner typed into a field; take the characters back out.
		if (target instanceof HTMLInputElement || target instanceof HTMLTextAreaElement) {
			const v = target.value;
			if (v.endsWith(typed)) {
				target.value = v.slice(0, -typed.length);
				target.dispatchEvent(new Event('input', { bubbles: true }));
			}
		}
		opts.onscan(code);
	};

	const onKey = (e: KeyboardEvent) => {
		if (opts.enabled && !opts.enabled()) return;
		if (e.ctrlKey || e.metaKey || e.altKey) return;
		const inField = isEditable(e.target);
		if (inField && !opts.captureInInputs) {
			// Fields that opt in handle scans themselves (see scanInput).
			return;
		}
		const now = performance.now();
		const gap = now - last;
		last = now;

		if (e.key === 'Enter' || e.key === 'Tab') {
			if (buffer.length >= minLength && gap <= maxGap * 3) {
				e.preventDefault();
				e.stopPropagation();
				emit();
			} else reset();
			return;
		}
		const phys = physicalChar(e);
		// Dead keys / unidentified keys on some layouts: fall back to the physical key.
		const ch = e.key.length === 1 ? e.key : phys;
		if (!ch) return;
		if (buffer && gap > maxGap) reset();
		if (!buffer) startedIn = inField ? (e.target as HTMLElement) : null;
		buffer += ch;
		physical += phys ?? ch;
		if (timer) clearTimeout(timer);
		// Some scanners send no terminator: accept after a short pause.
		timer = setTimeout(() => {
			if (buffer.length >= minLength) emit();
			else reset();
		}, Math.max(120, maxGap * 4));
	};

	window.addEventListener('keydown', onKey, true);
	return () => {
		window.removeEventListener('keydown', onKey, true);
		reset();
	};
}

/**
 * Makes a text input scanner-friendly: the scanner's closing Enter becomes a
 * scan (instead of submitting the form), and codes typed through a non-US
 * keyboard layout are recovered from the physical keys. Usable as a Svelte
 * action (use:scanInput) or called with an element; returns a cleanup.
 */
export function scanInput(node: HTMLInputElement, onscan: (code: string) => void) {
	let handler = onscan;
	let typed = '';
	let physical = '';
	let last = 0;
	const onKey = (e: KeyboardEvent) => {
		const now = performance.now();
		if (now - last > 80) {
			typed = '';
			physical = '';
		}
		last = now;
		if (e.key === 'Enter') {
			e.preventDefault();
			let value = node.value;
			const fixed = typed.length >= 4 ? chooseScan(typed, physical) : typed;
			if (fixed !== typed && value.endsWith(typed)) {
				value = value.slice(0, -typed.length) + fixed;
				node.value = value;
				node.dispatchEvent(new Event('input', { bubbles: true }));
			}
			typed = '';
			physical = '';
			if (value.trim()) handler(value);
			return;
		}
		if (e.key.length === 1) {
			typed += e.key;
			physical += physicalChar(e) ?? e.key;
		}
	};
	node.addEventListener('keydown', onKey);
	return {
		update(next: (code: string) => void) {
			handler = next;
		},
		destroy() {
			node.removeEventListener('keydown', onKey);
		}
	};
}

/** Short success / error feedback: a tone and, on phones, a vibration. */
export function scanFeedback(ok: boolean) {
	try {
		navigator.vibrate?.(ok ? 40 : [60, 50, 60]);
		const Ctx = window.AudioContext || (window as any).webkitAudioContext;
		if (!Ctx) return;
		const ctx = new Ctx();
		const osc = ctx.createOscillator();
		const gain = ctx.createGain();
		osc.type = ok ? 'sine' : 'square';
		osc.frequency.value = ok ? 1046 : 220;
		gain.gain.value = ok ? 0.08 : 0.05;
		osc.connect(gain);
		gain.connect(ctx.destination);
		osc.start();
		osc.stop(ctx.currentTime + (ok ? 0.08 : 0.18));
		setTimeout(() => void ctx.close(), 300);
	} catch {
		/* feedback is optional */
	}
}
