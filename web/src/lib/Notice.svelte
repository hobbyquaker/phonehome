<script lang="ts">
	// The one way errors are shown: what happened, and a button that helps.
	import { t } from './text';
	import type { ApiError } from './api';
	let { error, retry }: { error: ApiError | null; retry?: () => void } = $props();
</script>

{#if error}
	<div class="note bad" role="alert">
		<div>
			{error.message}
			{#if error.detail}<details><summary>{t.app.original}</summary><pre>{error.detail}</pre></details>{/if}
		</div>
		{#if retry}<button class="btn" onclick={retry}>{t.common.retry}</button>{/if}
	</div>
{/if}
