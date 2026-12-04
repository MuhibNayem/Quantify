import { browser } from '$app/environment';

const MUTE_KEY = 'quantify_pos_sound_muted';

let audioCtx: AudioContext | null = null;

function getAudioContext(): AudioContext | null {
	if (!browser || typeof window === 'undefined') return null;
	const Ctx =
		window.AudioContext ||
		(window as unknown as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext;
	if (!Ctx) return null;
	if (!audioCtx) {
		try {
			audioCtx = new Ctx();
		} catch {
			return null;
		}
	}
	if (audioCtx.state === 'suspended') {
		void audioCtx.resume().catch(() => {});
	}
	return audioCtx;
}

export function isSoundMuted(): boolean {
	if (!browser) return false;
	try {
		return window.localStorage.getItem(MUTE_KEY) === 'true';
	} catch {
		return false;
	}
}

export function setSoundMuted(muted: boolean): void {
	if (!browser) return;
	try {
		window.localStorage.setItem(MUTE_KEY, muted ? 'true' : 'false');
	} catch {
		// Ignore storage restrictions
	}
}

export function playScanBeep(): void {
	if (isSoundMuted()) return;
	const ctx = getAudioContext();
	if (!ctx) return;
	try {
		const osc = ctx.createOscillator();
		const gain = ctx.createGain();
		osc.type = 'sine';
		osc.frequency.setValueAtTime(1046.5, ctx.currentTime); // Crisp C6 scan tone
		gain.gain.setValueAtTime(0.06, ctx.currentTime);
		gain.gain.exponentialRampToValueAtTime(0.001, ctx.currentTime + 0.065);
		osc.connect(gain);
		gain.connect(ctx.destination);
		osc.start();
		osc.stop(ctx.currentTime + 0.07);
	} catch {
		// Ignore audio context errors
	}
}

export function playErrorTone(): void {
	if (isSoundMuted()) return;
	const ctx = getAudioContext();
	if (!ctx) return;
	try {
		const now = ctx.currentTime;
		const osc = ctx.createOscillator();
		const gain = ctx.createGain();
		osc.type = 'triangle';
		osc.frequency.setValueAtTime(240, now);
		osc.frequency.setValueAtTime(185, now + 0.08);
		gain.gain.setValueAtTime(0.08, now);
		gain.gain.exponentialRampToValueAtTime(0.001, now + 0.18);
		osc.connect(gain);
		gain.connect(ctx.destination);
		osc.start(now);
		osc.stop(now + 0.19);
	} catch {
		// Ignore audio context errors
	}
}

export function playSuccessChime(): void {
	if (isSoundMuted()) return;
	const ctx = getAudioContext();
	if (!ctx) return;
	try {
		const now = ctx.currentTime;
		const osc = ctx.createOscillator();
		const gain = ctx.createGain();
		osc.type = 'sine';
		osc.frequency.setValueAtTime(784, now); // G5
		osc.frequency.setValueAtTime(1046.5, now + 0.06); // C6
		gain.gain.setValueAtTime(0.06, now);
		gain.gain.exponentialRampToValueAtTime(0.001, now + 0.18);
		osc.connect(gain);
		gain.connect(ctx.destination);
		osc.start(now);
		osc.stop(now + 0.19);
	} catch {
		// Ignore audio context errors
	}
}
