<script lang="ts">
	import { cn } from '$lib/utils';

	let {
		size = 36,
		class: className = '',
		variant = 'brand'
	} = $props<{
		size?: number;
		class?: string;
		variant?: 'brand' | 'monochrome';
	}>();

	const uid = $props.id();
	const gradA = `bm-grad-a-${uid}`;
	const gradB = `bm-grad-b-${uid}`;
	const glow = `bm-glow-${uid}`;
</script>

<svg
	width={size}
	height={size}
	viewBox="0 0 40 40"
	fill="none"
	xmlns="http://www.w3.org/2000/svg"
	class={cn('shrink-0 transition-transform duration-300 ease-out', className)}
	aria-hidden="true"
>
	<defs>
		{#if variant === 'brand'}
			<linearGradient id={gradA} x1="4" y1="4" x2="36" y2="36" gradientUnits="userSpaceOnUse">
				<stop offset="0%" stop-color="hsl(238 84% 64%)" />
				<stop offset="52%" stop-color="hsl(198 86% 52%)" />
				<stop offset="100%" stop-color="hsl(168 74% 44%)" />
			</linearGradient>
			<linearGradient id={gradB} x1="8" y1="10" x2="32" y2="30" gradientUnits="userSpaceOnUse">
				<stop offset="0%" stop-color="#ffffff" stop-opacity="0.98" />
				<stop offset="100%" stop-color="hsl(210 100% 94%)" stop-opacity="0.88" />
			</linearGradient>
			<radialGradient id={glow} cx="0" cy="0" r="1" gradientUnits="userSpaceOnUse" gradientTransform="translate(12 10) rotate(50) scale(26)">
				<stop offset="0%" stop-color="#ffffff" stop-opacity="0.35" />
				<stop offset="100%" stop-color="#ffffff" stop-opacity="0" />
			</radialGradient>
		{:else}
			<linearGradient id={gradA} x1="4" y1="4" x2="36" y2="36" gradientUnits="userSpaceOnUse">
				<stop offset="0%" stop-color="currentColor" stop-opacity="0.18" />
				<stop offset="100%" stop-color="currentColor" stop-opacity="0.08" />
			</linearGradient>
			<linearGradient id={gradB} x1="8" y1="10" x2="32" y2="30" gradientUnits="userSpaceOnUse">
				<stop offset="0%" stop-color="currentColor" />
				<stop offset="100%" stop-color="currentColor" stop-opacity="0.78" />
			</linearGradient>
		{/if}
	</defs>

	<!-- Squircle vessel -->
	<rect
		x="2"
		y="2"
		width="36"
		height="36"
		rx="11"
		fill={`url(#${gradA})`}
		stroke={variant === 'brand' ? 'rgba(255,255,255,0.38)' : 'currentColor'}
		stroke-opacity={variant === 'brand' ? undefined : '0.25'}
		stroke-width="1"
	/>
	{#if variant === 'brand'}
		<rect x="2" y="2" width="36" height="36" rx="11" fill={`url(#${glow})`} />
	{/if}

	<!-- Isometric stacked ledger cubes / precision Q-prism mark -->
	<path
		d="M20 8.75L29.75 14.38V25.62L20 31.25L10.25 25.62V14.38L20 8.75Z"
		stroke={`url(#${gradB})`}
		stroke-width="1.9"
		stroke-linejoin="round"
		fill={variant === 'brand' ? 'rgba(255,255,255,0.09)' : 'none'}
	/>
	<path
		d="M10.5 14.6L20 20L29.5 14.6M20 20V30.8"
		stroke={`url(#${gradB})`}
		stroke-width="1.85"
		stroke-linecap="round"
		stroke-linejoin="round"
	/>
	<!-- Precision node accent -->
	<circle
		cx="20"
		cy="20"
		r="2.45"
		fill={variant === 'brand' ? '#ffffff' : 'currentColor'}
		fill-opacity={variant === 'brand' ? '0.96' : '0.9'}
	/>
</svg>
