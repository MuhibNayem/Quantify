<!-- Daily revenue (area) and gross profit (line), with a hover readout.
     Drawn as plain SVG so it scales cleanly and matches the theme. -->
<script lang="ts">
	type Point = { date: string; revenue: number; profit: number; orders: number };
	let {
		points,
		format,
		locale = undefined,
		onselect
	}: { points: Point[]; format: (n: number) => string; locale?: string; onselect?: (date: string) => void } = $props();

	const W = 1000;
	const H = 260;
	const PAD = { top: 16, right: 12, bottom: 28, left: 12 };

	let hover = $state<number | null>(null);
	let svgEl = $state<SVGSVGElement | null>(null);

	const peak = $derived(Math.max(1, ...points.map((p) => Math.max(p.revenue, p.profit))));
	const niceMax = $derived.by(() => {
		const mag = Math.pow(10, Math.floor(Math.log10(peak)));
		const steps = [1, 1.5, 2, 2.5, 3, 4, 5, 6, 8, 10];
		return (steps.find((s) => s * mag >= peak * 1.08) ?? 10) * mag;
	});
	const x = (i: number) => cx(i);
	const y = (v: number) => PAD.top + (1 - Math.max(0, v) / niceMax) * (H - PAD.top - PAD.bottom);

	const slot = $derived((W - PAD.left - PAD.right) / Math.max(1, points.length));
	const barW = $derived(Math.max(2, Math.min(38, slot * 0.62)));
	// Bars sit in equal slots; x() is the slot centre.
	const cx = (i: number) => PAD.left + slot * (i + 0.5);
	const bars = $derived(
		points.map((p, i) => ({ x: cx(i) - barW / 2, y: y(p.revenue), h: Math.max(0, y(0) - y(p.revenue)), i }))
	);
	const profitLine = $derived(points.map((p, i) => `${i ? 'L' : 'M'} ${cx(i)} ${y(p.profit)}`).join(' '));
	const grid = $derived([0.25, 0.5, 0.75, 1].map((f) => ({ v: niceMax * f, y: y(niceMax * f) })));
	const ticks = $derived.by(() => {
		const n = points.length;
		if (!n) return [];
		const want = Math.min(n, 7);
		const step = Math.max(1, Math.round((n - 1) / Math.max(1, want - 1)));
		const idx: number[] = [];
		for (let i = 0; i < n; i += step) idx.push(i);
		if (idx[idx.length - 1] !== n - 1) {
			if (n - 1 - idx[idx.length - 1] < step / 2) idx.pop();
			idx.push(n - 1);
		}
		return idx;
	});
	const fmtDate = (d: string, long = false) =>
		new Date(d + 'T00:00:00').toLocaleDateString(locale, long ? { weekday: 'short', day: 'numeric', month: 'short' } : { day: 'numeric', month: 'short' });

	function onKey(e: KeyboardEvent) {
		if (!points.length) return;
		if (e.key === 'ArrowRight' || e.key === 'ArrowLeft') {
			e.preventDefault();
			const step = e.key === 'ArrowRight' ? 1 : -1;
			hover = Math.min(points.length - 1, Math.max(0, (hover ?? (step > 0 ? -1 : points.length)) + step));
		} else if ((e.key === 'Enter' || e.key === ' ') && hover !== null && points[hover]?.orders) {
			e.preventDefault();
			onselect?.(points[hover].date);
		}
	}

	function onMove(e: PointerEvent) {
		if (!svgEl || !points.length) return;
		const r = svgEl.getBoundingClientRect();
		const px = ((e.clientX - r.left) / r.width) * W;
		hover = Math.min(points.length - 1, Math.max(0, Math.floor((px - PAD.left) / slot)));
	}
	const hp = $derived(hover !== null ? points[hover] : null);
	const compact = (n: number) =>
		new Intl.NumberFormat(locale, { notation: 'compact', maximumFractionDigits: 1 }).format(n);
</script>

<div class="tc">
<div class="tc-plot">
	<!-- svelte-ignore a11y_no_noninteractive_tabindex: it is focusable only when role is "button" (onselect set). -->
	<svg
		bind:this={svgEl}
		viewBox="0 0 {W} {H}"
		preserveAspectRatio="none"
		class="tc-svg"
		role={onselect ? 'button' : 'img'}
		tabindex={onselect ? 0 : undefined}
		aria-label={onselect ? 'Daily revenue chart. Use the arrow keys to move between days and Enter to see that day’s orders.' : 'Daily revenue (bars) and gross profit (line)'}
		onkeydown={onKey}
		onpointermove={onMove}
		onpointerleave={() => (hover = null)}
		onclick={() => hover !== null && points[hover]?.orders && onselect?.(points[hover].date)}
		style:cursor={onselect && hp?.orders ? 'pointer' : 'default'}
	>
		{#each grid as g (g.v)}
			<line x1={PAD.left} x2={W - PAD.right} y1={g.y} y2={g.y} class="tc-grid" />
		{/each}
		<line x1={PAD.left} x2={W - PAD.right} y1={y(0)} y2={y(0)} class="tc-base" />
		{#each bars as b (b.i)}
			<rect x={b.x} y={b.y} width={barW} height={b.h} rx={Math.min(4, barW / 3)} class="tc-bar" class:tc-bar-on={hover === b.i} />
		{/each}
		{#if points.length > 1}<path d={profitLine} class="tc-profit" />{/if}
		{#if hp && hover !== null}
			<circle cx={x(hover)} cy={y(hp.profit)} r="4" class="tc-dot tc-dot-profit" />
		{/if}
	</svg>
	<!-- Labels in HTML so text isn't stretched by the responsive viewBox. -->
	<div class="tc-y" aria-hidden="true">
		{#each grid as g (g.v)}<span style="top:{(g.y / H) * 100}%">{compact(g.v)}</span>{/each}
	</div>
	<div class="tc-x" aria-hidden="true">
		{#each ticks as i (i)}<span style="left:{(x(i) / W) * 100}%" class:tc-first={i === 0 && points.length > 6} class:tc-last={i === points.length - 1 && points.length > 6}>{fmtDate(points[i].date)}</span>{/each}
	</div>
	{#if hp && hover !== null}
		<div class="tc-tip" style="left:{(x(hover) / W) * 100}%" class:tc-tip-left={x(hover) > W * 0.7}>
			<p class="text-xs font-semibold">{fmtDate(hp.date, true)}</p>
			<p class="tc-tip-row"><span class="tc-sw"></span>Revenue <strong class="num-mono">{format(hp.revenue)}</strong></p>
			<p class="tc-tip-row"><span class="tc-sw tc-sw-profit"></span>Gross profit <strong class="num-mono">{format(hp.profit)}</strong></p>
			<p class="tc-tip-row text-muted-foreground">{hp.orders} order{hp.orders === 1 ? '' : 's'}{#if onselect && hp.orders} · click to see them{/if}</p>
		</div>
	{/if}
</div>
</div>

<style>
	.tc {
		padding: 0.75rem 1rem 1.75rem 3.5rem;
	}
	.tc-plot {
		position: relative;
	}
	.tc-svg:focus-visible {
		outline: 2px solid hsl(var(--ring));
		outline-offset: 4px;
		border-radius: 4px;
	}
	.tc-svg {
		display: block;
		width: 100%;
		height: 17rem;
		overflow: visible;
		touch-action: pan-y;
	}
	.tc-grid {
		stroke: hsl(var(--border) / 0.7);
		stroke-dasharray: 3 5;
		vector-effect: non-scaling-stroke;
	}
	.tc-base {
		stroke: hsl(var(--border));
		vector-effect: non-scaling-stroke;
	}
	.tc-bar {
		fill: hsl(var(--primary) / 0.78);
		transition: fill 120ms ease-out;
	}
	.tc-bar-on {
		fill: hsl(var(--primary));
	}
	.tc-profit {
		fill: none;
		stroke: hsl(var(--success));
		stroke-width: 2;
		stroke-dasharray: 5 4;
		vector-effect: non-scaling-stroke;
	}
	.tc-dot {
		fill: hsl(var(--primary));
		stroke: hsl(var(--card));
		stroke-width: 2;
		vector-effect: non-scaling-stroke;
	}
	.tc-dot-profit {
		fill: hsl(var(--success));
	}
	.tc-y span {
		position: absolute;
		right: 0.5rem;
		transform: translateY(-50%);
		font-size: 0.6875rem;
		text-align: right;
		color: hsl(var(--muted-foreground));
	}
	.tc-y {
		position: absolute;
		top: 0;
		left: -3.5rem;
		width: 3.5rem;
		height: 17rem;
	}
	.tc-x {
		position: absolute;
		left: 0;
		right: 0;
		bottom: -1.375rem;
		height: 1rem;
	}
	.tc-x span {
		position: absolute;
		transform: translateX(-50%);
		font-size: 0.6875rem;
		white-space: nowrap;
		color: hsl(var(--muted-foreground));
	}
	.tc-x .tc-first {
		transform: none;
	}
	.tc-x .tc-last {
		transform: translateX(-100%);
	}
	.tc-tip {
		position: absolute;
		top: 0.5rem;
		margin-left: 0.75rem;
		padding: 0.5rem 0.75rem;
		border-radius: var(--radius-md);
		background: hsl(var(--popover));
		box-shadow:
			var(--shadow-lg),
			0 0 0 1px hsl(var(--border));
		pointer-events: none;
		min-width: 13.5rem;
		white-space: nowrap;
		z-index: 2;
	}
	.tc-tip-left {
		transform: translateX(calc(-100% - 1.5rem));
	}
	.tc-tip-row {
		display: flex;
		align-items: center;
		gap: 0.375rem;
		margin-top: 0.25rem;
		font-size: 0.75rem;
	}
	.tc-tip-row strong {
		margin-left: auto;
		padding-left: 0.75rem;
	}
	.tc-sw {
		width: 0.625rem;
		height: 0.1875rem;
		border-radius: 2px;
		background: hsl(var(--primary));
	}
	.tc-sw-profit {
		background: hsl(var(--success));
	}
	@media (max-width: 640px) {
		.tc-svg,
		.tc-y {
			height: 13rem;
		}
	}
</style>
