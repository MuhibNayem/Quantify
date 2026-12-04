<script lang="ts">
	import { cn } from '$lib/utils';

	type IllustrationVariant =
		| 'empty-box'
		| 'analytics'
		| 'orders'
		| 'finance'
		| 'pos'
		| 'alerts'
		| 'users'
		| 'audit'
		| 'search';

	let {
		variant = 'empty-box',
		size = 112,
		class: className = ''
	} = $props<{
		variant?: IllustrationVariant;
		size?: number;
		class?: string;
	}>();

	const uid = $props.id();
	const bgGrad = `si-bg-${uid}`;
	const priGrad = `si-pri-${uid}`;
	const secGrad = `si-sec-${uid}`;
</script>

<svg
	width={size}
	height={size}
	viewBox="0 0 120 120"
	fill="none"
	xmlns="http://www.w3.org/2000/svg"
	class={cn('shrink-0 select-none', className)}
	aria-hidden="true"
>
	<defs>
		<radialGradient id={bgGrad} cx="0" cy="0" r="1" gradientUnits="userSpaceOnUse" gradientTransform="translate(60 58) rotate(90) scale(52)">
			<stop offset="0%" stop-color="hsl(232 84% 64%)" stop-opacity="0.22" />
			<stop offset="55%" stop-color="hsl(188 82% 52%)" stop-opacity="0.10" />
			<stop offset="100%" stop-color="hsl(210 60% 96%)" stop-opacity="0" />
		</radialGradient>
		<linearGradient id={priGrad} x1="22" y1="22" x2="98" y2="98" gradientUnits="userSpaceOnUse">
			<stop offset="0%" stop-color="hsl(236 82% 62%)" />
			<stop offset="55%" stop-color="hsl(198 84% 50%)" />
			<stop offset="100%" stop-color="hsl(166 70% 45%)" />
		</linearGradient>
		<linearGradient id={secGrad} x1="24" y1="88" x2="96" y2="30" gradientUnits="userSpaceOnUse">
			<stop offset="0%" stop-color="hsl(262 72% 66%)" stop-opacity="0.32" />
			<stop offset="100%" stop-color="hsl(186 80% 56%)" stop-opacity="0.14" />
		</linearGradient>
	</defs>

	<!-- Ambient halo -->
	<circle cx="60" cy="58" r="52" fill={`url(#${bgGrad})`} />
	<!-- Subtle orbital ring -->
	<ellipse
		cx="60"
		cy="62"
		rx="42"
		ry="15"
		transform="rotate(-14 60 62)"
		stroke={`url(#${priGrad})`}
		stroke-opacity="0.24"
		stroke-width="1.25"
		stroke-dasharray="4 4"
	/>

	{#if variant === 'analytics'}
		<!-- Frosted glass card back -->
		<rect x="24" y="28" width="72" height="58" rx="14" fill={`url(#${secGrad})`} stroke={`url(#${priGrad})`} stroke-opacity="0.35" stroke-width="1.5" />
		<!-- Rising harmonic bars -->
		<rect x="36" y="58" width="9" height="18" rx="4.5" fill={`url(#${priGrad})`} fill-opacity="0.45" />
		<rect x="50" y="48" width="9" height="28" rx="4.5" fill={`url(#${priGrad})`} fill-opacity="0.68" />
		<rect x="64" y="53" width="9" height="23" rx="4.5" fill={`url(#${priGrad})`} fill-opacity="0.56" />
		<rect x="78" y="39" width="9" height="37" rx="4.5" fill={`url(#${priGrad})`} />
		<!-- Trend polyline -->
		<path d="M38 50L54 40L68 45L83 32" stroke={`url(#${priGrad})`} stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" />
		<circle cx="83" cy="32" r="3.5" fill="hsl(166 74% 46%)" stroke="white" stroke-width="1.5" />
	{:else if variant === 'orders'}
		<rect x="28" y="25" width="64" height="70" rx="14" fill={`url(#${secGrad})`} stroke={`url(#${priGrad})`} stroke-opacity="0.38" stroke-width="1.5" />
		<path d="M40 42H80M40 54H72M40 66H64" stroke={`url(#${priGrad})`} stroke-width="2.6" stroke-linecap="round" stroke-opacity="0.72" />
		<circle cx="77" cy="76" r="14" fill={`url(#${priGrad})`} />
		<path d="M71.5 76L75.2 79.8L83 72" stroke="white" stroke-width="2.3" stroke-linecap="round" stroke-linejoin="round" />
	{:else if variant === 'finance'}
		<rect x="24" y="34" width="72" height="52" rx="14" fill={`url(#${secGrad})`} stroke={`url(#${priGrad})`} stroke-opacity="0.38" stroke-width="1.5" />
		<circle cx="60" cy="60" r="17" fill={`url(#${priGrad})`} fill-opacity="0.18" stroke={`url(#${priGrad})`} stroke-width="2" />
		<path d="M60 50V70M64.5 54.5C64.5 52.8 62.5 51.5 60 51.5C57.5 51.5 55.5 52.8 55.5 54.8C55.5 57.1 58 58 60.2 58.7C62.5 59.4 64.5 60.4 64.5 62.8C64.5 64.9 62.5 66.4 60 66.4C57.5 66.4 55.5 65.1 55.5 63.3" stroke={`url(#${priGrad})`} stroke-width="2.1" stroke-linecap="round" />
		<circle cx="84" cy="44" r="3.5" fill="hsl(198 84% 52%)" fill-opacity="0.7" />
	{:else if variant === 'pos'}
		<rect x="24" y="28" width="72" height="60" rx="14" fill={`url(#${secGrad})`} stroke={`url(#${priGrad})`} stroke-opacity="0.38" stroke-width="1.5" />
		<rect x="33" y="37" width="54" height="16" rx="6" fill="white" fill-opacity="0.45" stroke={`url(#${priGrad})`} stroke-opacity="0.3" />
		<path d="M40 45H66" stroke={`url(#${priGrad})`} stroke-width="2.4" stroke-linecap="round" />
		<circle cx="40" cy="66" r="4" fill={`url(#${priGrad})`} fill-opacity="0.6" />
		<circle cx="53" cy="66" r="4" fill={`url(#${priGrad})`} fill-opacity="0.6" />
		<circle cx="66" cy="66" r="4" fill={`url(#${priGrad})`} fill-opacity="0.6" />
		<rect x="75" y="61" width="12" height="19" rx="5" fill={`url(#${priGrad})`} />
	{:else if variant === 'alerts'}
		<path d="M60 28C47.8 28 38 37.8 38 50V64L31 74H89L82 64V50C82 37.8 72.2 28 60 28Z" fill={`url(#${secGrad})`} stroke={`url(#${priGrad})`} stroke-width="2" stroke-linejoin="round" />
		<path d="M52 76C53.2 80.1 56.3 83 60 83C63.7 83 66.8 80.1 68 76" stroke={`url(#${priGrad})`} stroke-width="2.2" stroke-linecap="round" />
		<circle cx="79" cy="36" r="7" fill={`url(#${priGrad})`} />
		<circle cx="79" cy="36" r="3" fill="white" />
	{:else if variant === 'users'}
		<circle cx="52" cy="46" r="12" fill={`url(#${secGrad})`} stroke={`url(#${priGrad})`} stroke-width="2" />
		<path d="M31 82C31 70.9 40.4 62 52 62C63.6 62 73 70.9 73 82" fill={`url(#${secGrad})`} stroke={`url(#${priGrad})`} stroke-width="2" stroke-linecap="round" />
		<circle cx="78" cy="49" r="8" fill={`url(#${priGrad})`} fill-opacity="0.22" stroke={`url(#${priGrad})`} stroke-width="1.6" />
		<path d="M74 79C75.5 72 80 68 86 67" stroke={`url(#${priGrad})`} stroke-width="1.8" stroke-linecap="round" />
	{:else if variant === 'audit'}
		<path d="M60 24L86 35V57C86 73.5 74.8 87.2 60 93C45.2 87.2 34 73.5 34 57V35L60 24Z" fill={`url(#${secGrad})`} stroke={`url(#${priGrad})`} stroke-width="2" stroke-linejoin="round" />
		<path d="M49 58L56.5 65.5L72 50" stroke={`url(#${priGrad})`} stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round" />
	{:else if variant === 'search'}
		<circle cx="54" cy="54" r="22" fill={`url(#${secGrad})`} stroke={`url(#${priGrad})`} stroke-width="2.2" />
		<path d="M70 70L88 88" stroke={`url(#${priGrad})`} stroke-width="3.2" stroke-linecap="round" />
		<path d="M46 49C48 45 51.5 43.5 55.5 44" stroke="white" stroke-opacity="0.7" stroke-width="2" stroke-linecap="round" />
	{:else}
		<!-- Isometric empty glass cube -->
		<path d="M60 26L88 41.5V74.5L60 90L32 74.5V41.5L60 26Z" fill={`url(#${secGrad})`} stroke={`url(#${priGrad})`} stroke-width="2" stroke-linejoin="round" />
		<path d="M32.5 42L60 57.5L87.5 42M60 57.5V89.5" stroke={`url(#${priGrad})`} stroke-width="2" stroke-linecap="round" stroke-linejoin="round" />
		<circle cx="60" cy="57.5" r="4" fill={`url(#${priGrad})`} />
		<circle cx="88" cy="30" r="3" fill="hsl(198 84% 52%)" fill-opacity="0.65" />
		<circle cx="29" cy="80" r="2.2" fill="hsl(258 78% 64%)" fill-opacity="0.55" />
	{/if}
</svg>
