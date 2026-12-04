<script lang="ts">
	import { Sparkles } from 'lucide-svelte';
	import { DateRangeInput } from '$lib/components/ui/date-input';
	import { t } from '$lib/i18n';

	type Props = {
		start: string;
		end: string;
		onRefresh: () => void;
	};

	let { start = $bindable(), end = $bindable(), onRefresh }: Props = $props();
</script>

<div class="panel flex items-center gap-2 p-1.5">
	<DateRangeInput bind:from={start} bind:to={end} class="w-64" ariaLabel="Report period" onchange={onRefresh} />
	<button
		type="button"
		onclick={onRefresh}
		title={$t('reports.actions.refresh')}
		aria-label={$t('reports.actions.refresh')}
		class="btn-soothe inline-flex h-9 w-9 items-center justify-center p-0 whitespace-nowrap"
	>
		<Sparkles class="h-4 w-4" />
	</button>
</div>
