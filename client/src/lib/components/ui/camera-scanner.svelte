<script lang="ts">
	import { onDestroy } from 'svelte';
	import * as Dialog from '$lib/components/ui/dialog';
	import { Button } from '$lib/components/ui/button';
	import { Input } from '$lib/components/ui/input';
	import { Camera, SwitchCamera, Keyboard, CheckCircle2, AlertTriangle, Flashlight } from 'lucide-svelte';
	import { parseScan } from '$lib/scanner/codes';
	import { scanFeedback } from '$lib/scanner/wedge';

	type CameraOption = { id: string; label: string };
	type Props = {
		open: boolean;
		title?: string;
		continuous?: boolean;
		onscan: (code: string) => void;
	};

	let {
		open = $bindable(false),
		title = 'Scan Product QR / Barcode',
		continuous = $bindable(false),
		onscan
	}: Props = $props();

	const elementId = `qr-reader-${Math.random().toString(36).slice(2, 9)}`;
	let cameras = $state<CameraOption[]>([]);
	let selectedCameraId = $state('');
	let starting = $state(false);
	let errorMsg = $state('');
	let manualCode = $state('');
	let lastScanned = $state('');
	let lastScanAt = 0;

	type QrInstance = {
		stop: () => Promise<void>;
		applyVideoConstraints?: (c: MediaTrackConstraints) => Promise<void>;
		getRunningTrackCapabilities?: () => MediaTrackCapabilities & { torch?: boolean };
		clear: () => void;
		start: (
			cameraIdOrConfig: string | { facingMode: string },
			config: Record<string, unknown>,
			onSuccess: (decodedText: string) => void,
			onFailure?: () => void
		) => Promise<void>;
	};
	let scanner: QrInstance | null = null;
	let runSeq = 0;

	let torchAvailable = $state(false);
	let torchOn = $state(false);
	let rejected = $state('');

	async function toggleTorch() {
		if (!scanner?.applyVideoConstraints) return;
		try {
			await scanner.applyVideoConstraints({ advanced: [{ torch: !torchOn } as any] });
			torchOn = !torchOn;
		} catch {
			torchAvailable = false;
		}
	}

	async function stopScanner() {
		runSeq++;
		if (!scanner) return;
		const active = scanner;
		scanner = null;
		try {
			await active.stop();
		} catch {
			// Ignore if scanner never reached running state.
		}
		try {
			active.clear();
		} catch {
			// Ignore DOM cleanup race if dialog already closed.
		}
	}

	function handleDecoded(code: string, fromCamera = true) {
		const parsed = parseScan(code);
		const clean = parsed.code;
		if (!clean) return;
		// A wrong GTIN check digit from the camera is a misread: keep scanning.
		if (fromCamera && parsed.checksumOk === false) {
			rejected = clean;
			return;
		}
		rejected = '';
		const now = Date.now();
		if (clean === lastScanned && now - lastScanAt < 1500) return;
		lastScanned = clean;
		lastScanAt = now;
		scanFeedback(true);
		onscan(clean);
		if (!continuous) {
			open = false;
		}
	}

	async function startScanner(preferredCameraId?: string) {
		if (typeof window === 'undefined' || !open) return;
		await stopScanner();
		const seq = ++runSeq;
		starting = true;
		errorMsg = '';

		try {
			const { Html5Qrcode, Html5QrcodeSupportedFormats } = await import('html5-qrcode');
			if (seq !== runSeq || !open) return;

			if (cameras.length === 0) {
				try {
					const found = await Html5Qrcode.getCameras();
					if (seq !== runSeq || !open) return;
					cameras = found.map((c, idx) => ({
						id: c.id,
						label: c.label || `Camera ${idx + 1}`
					}));
					if (!preferredCameraId && cameras.length > 0) {
						const rear = cameras.find((c) => /back|rear|environment/i.test(c.label));
						if (rear) selectedCameraId = rear.id;
					}
				} catch {
					// Proceed directly with facingMode fallback.
				}
			}

			const host = document.getElementById(elementId);
			if (!host) {
				starting = false;
				return;
			}

			const instance = new Html5Qrcode(elementId, {
				verbose: false,
				// Uses the browser's native BarcodeDetector where available
				// (Chrome, Edge, Android): faster and far more accurate on 1-D codes.
				experimentalFeatures: { useBarCodeDetectorIfSupported: true },
				formatsToSupport: [
					Html5QrcodeSupportedFormats.ITF,
					Html5QrcodeSupportedFormats.CODABAR,
					Html5QrcodeSupportedFormats.CODE_93,
					Html5QrcodeSupportedFormats.DATA_MATRIX,
					Html5QrcodeSupportedFormats.QR_CODE,
					Html5QrcodeSupportedFormats.CODE_128,
					Html5QrcodeSupportedFormats.EAN_13,
					Html5QrcodeSupportedFormats.EAN_8,
					Html5QrcodeSupportedFormats.UPC_A,
					Html5QrcodeSupportedFormats.UPC_E,
					Html5QrcodeSupportedFormats.CODE_39
				]
			}) as unknown as QrInstance;
			scanner = instance;

			const camConfig: string | { facingMode: string } =
				preferredCameraId || selectedCameraId || { facingMode: 'environment' };
			await instance.start(
				camConfig,
				{
					fps: 15,
					// A wide, short window suits 1-D barcodes; QR codes still fit.
					qrbox: (w: number, h: number) => ({
						width: Math.floor(Math.min(w * 0.86, 420)),
						height: Math.floor(Math.min(h * 0.5, 200))
					}),
					aspectRatio: 1.6
				},
				(text) => handleDecoded(text),
				() => {}
			);
			try {
				torchAvailable = !!instance.getRunningTrackCapabilities?.()?.torch;
			} catch {
				torchAvailable = false;
			}
			torchOn = false;
		} catch (err) {
			if (seq !== runSeq || !open) {
				await stopScanner();
				return;
			}
			const msg = err instanceof Error ? err.message : 'Unable to start camera';
			if (msg.toLowerCase().includes('abort') || msg.toLowerCase().includes('interrupted')) {
				await stopScanner();
				return;
			}
			errorMsg =
				'Camera unavailable (' +
				msg +
				'). Allow browser camera access over HTTPS or enter code manually below.';
			await stopScanner();
		} finally {
			if (seq === runSeq) starting = false;
		}
	}

	async function switchCamera() {
		if (cameras.length < 2) return;
		const idx = cameras.findIndex((c) => c.id === selectedCameraId);
		const next = cameras[(idx + 1) % cameras.length];
		selectedCameraId = next.id;
		await startScanner(next.id);
	}

	function submitManual() {
		const clean = manualCode.trim();
		if (!clean) return;
		manualCode = '';
		handleDecoded(clean, false);
	}

	$effect(() => {
		if (open) {
			lastScanned = '';
			lastScanAt = 0;
			const timer = setTimeout(() => {
				void startScanner();
			}, 60);
			return () => {
				clearTimeout(timer);
				void stopScanner();
			};
		} else {
			void stopScanner();
		}
	});

	onDestroy(() => {
		void stopScanner();
	});
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="sm:max-w-[460px]">
		<Dialog.Header>
			<Dialog.Title class="flex items-center gap-2">
				<Camera class="h-4 w-4 text-primary" />
				{title}
			</Dialog.Title>
			<Dialog.Description>
				Hold the barcode inside the frame. A USB or Bluetooth scanner works too: just scan.
			</Dialog.Description>
		</Dialog.Header>

		<div class="space-y-3 py-2">
			<div class="relative overflow-hidden rounded-xl border border-border/80 bg-black/90">
				<div id={elementId} class="min-h-[260px] w-full"></div>
				{#if starting}
					<div
						class="absolute inset-0 flex flex-col items-center justify-center gap-2 bg-black/60 text-xs text-white"
					>
						<Camera class="h-6 w-6 animate-pulse" />
						<span>Starting camera...</span>
					</div>
				{/if}
			</div>

			{#if errorMsg}
				<div
					class="flex items-start gap-2 rounded-lg border border-warning/40 bg-warning/10 p-2.5 text-xs text-foreground"
				>
					<AlertTriangle class="mt-0.5 h-4 w-4 shrink-0 text-warning" />
					<span>{errorMsg}</span>
				</div>
			{/if}

			{#if rejected}
				<div class="flex items-center gap-2 rounded-lg border border-warning/30 bg-warning/10 px-3 py-2 text-xs">
					<AlertTriangle class="h-4 w-4 shrink-0 text-warning" />
					<span>Unclear read ({rejected}). Hold steady and closer.</span>
				</div>
			{/if}

			{#if lastScanned}
				<div
					class="flex items-center gap-2 rounded-lg border border-success/30 bg-success/10 px-3 py-2 text-xs text-foreground"
				>
					<CheckCircle2 class="h-4 w-4 shrink-0 text-success" />
					<span>Scanned: <strong class="num-mono">{lastScanned}</strong></span>
				</div>
			{/if}

			<div class="flex flex-wrap items-center justify-between gap-2 text-xs">
				<label class="flex cursor-pointer items-center gap-2 text-muted-foreground select-none">
					<input type="checkbox" bind:checked={continuous} class="rounded border-border" />
					Keep scanning multiple items
				</label>
				<div class="flex items-center gap-2">
				{#if torchAvailable}
					<Button variant="outline" size="sm" onclick={toggleTorch} class="h-8 gap-1.5 text-xs" aria-pressed={torchOn}>
						<Flashlight class="h-3.5 w-3.5" />
						{torchOn ? 'Light off' : 'Light on'}
					</Button>
				{/if}
				{#if cameras.length > 1}
					<Button variant="outline" size="sm" onclick={switchCamera} class="h-8 gap-1.5 text-xs">
						<SwitchCamera class="h-3.5 w-3.5" />
						Switch Camera
					</Button>
				{/if}
				</div>
			</div>

			<div class="flex items-center gap-2 pt-1">
				<Keyboard class="h-4 w-4 shrink-0 text-muted-foreground" />
				<Input
					bind:value={manualCode}
					placeholder="Or type/paste code..."
					class="glass-input h-9 flex-1 text-sm"
					onkeydown={(e) => {
						if (e.key === 'Enter') submitManual();
					}}
				/>
				<Button variant="outline" size="sm" onclick={submitManual} class="h-9">Apply</Button>
			</div>
		</div>

		<Dialog.Footer>
			<Button variant="outline" onclick={() => (open = false)}>Close</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>
