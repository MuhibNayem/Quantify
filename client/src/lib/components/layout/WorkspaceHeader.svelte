<!-- client/src/lib/components/layout/WorkspaceHeader.svelte
     Shared header for workspace pages whose sections live in the sidebar
     sub-menu (?view=…): a breadcrumb back to the workspace, the section
     title and description, and page actions. -->
<script lang="ts">
	import type { ComponentType, Snippet } from 'svelte';
	import { ChevronRight } from 'lucide-svelte';

	let {
		workspace,
		workspaceHref,
		section,
		description = '',
		icon,
		actions
	}: {
		workspace: string;
		workspaceHref: string;
		section: string;
		description?: string;
		icon?: ComponentType;
		actions?: Snippet;
	} = $props();
</script>

<header class="ws-header" data-animate="fade-up">
	<div class="flex min-w-0 items-start gap-4">
		{#if icon}
			{@const Icon = icon as any}
			<span class="ws-icon" aria-hidden="true"><Icon class="h-5 w-5" /></span>
		{/if}
		<div class="min-w-0">
			<nav aria-label="Breadcrumb" class="overline flex items-center gap-1.5 text-muted-foreground">
				<a href={workspaceHref} class="hover:text-foreground">{workspace}</a>
				<ChevronRight class="h-3 w-3" />
				<span class="text-primary" aria-current="page">{section}</span>
			</nav>
			<h1 class="page-title mt-1">{section}</h1>
			{#if description}<p class="page-sub">{description}</p>{/if}
		</div>
	</div>
	{#if actions}
		<div class="flex flex-wrap items-center gap-2">{@render actions()}</div>
	{/if}
</header>

<style>
	.ws-header {
		display: flex;
		flex-wrap: wrap;
		align-items: flex-end;
		justify-content: space-between;
		gap: 1.25rem;
	}
	.ws-icon {
		display: grid;
		place-items: center;
		width: 3rem;
		height: 3rem;
		flex: none;
		border-radius: var(--radius-lg);
		color: hsl(var(--primary));
		background: linear-gradient(145deg, hsl(var(--primary) / 0.14), hsl(var(--primary) / 0.04));
		box-shadow: inset 0 0 0 1px hsl(var(--primary) / 0.18);
	}
	nav a:focus-visible {
		outline: 2px solid hsl(var(--ring));
		outline-offset: 2px;
		border-radius: 4px;
	}
</style>
