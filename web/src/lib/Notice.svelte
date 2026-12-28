<script lang="ts">
	// The one way errors are shown: what happened, and a button that helps.
	import type { ApiError } from './api';
	let { error, retry }: { error: ApiError | null; retry?: () => void } = $props();
</script>

{#if error}
	<div class="note bad" role="alert">
		<div>
			{error.message}
			{#if error.detail}<details><summary>Originalmeldung</summary><pre>{error.detail}</pre></details>{/if}
		</div>
		{#if retry}<button class="btn" onclick={retry}>Noch einmal versuchen</button>{/if}
	</div>
{/if}
