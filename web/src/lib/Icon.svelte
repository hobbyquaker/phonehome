<script module lang="ts">
	export type IconName =
		| 'logo' | 'moon' | 'check' | 'close' | 'warn' | 'down' | 'right' | 'back' | 'flow' | 'devices' | 'bell' | 'settings' | 'pencil' | 'columns' | 'grip'
		// The categories of devices, by their keys:
		| 'speaker' | 'tv' | 'player' | 'console' | 'appliance' | 'camera' | 'network' | 'thing' | 'server' | 'computer' | 'phone' | 'guest' | 'unknown';
</script>

<script lang="ts">
	let { name, size = 14 }: { name: IconName; size?: number } = $props();
</script>

<svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
	{#if name === 'logo'}<path d="M3 11.5L10 5l7 6.5" /><path d="M5 10v9h10v-5" /><path d="M12 14h9M18 11l3 3-3 3" />
	{:else if name === 'moon'}<path d="M21 12.8A9 9 0 1 1 11.2 3a7 7 0 0 0 9.8 9.8z" />
	{:else if name === 'close'}<path d="M5 5l14 14M19 5L5 19" />
	{:else if name === 'warn'}<path d="M12 3.5L2.5 20h19z" /><path d="M12 10v4.5M12 17.3v.1" />
	{:else if name === 'down'}<path d="M5 9l7 7 7-7" />
	{:else if name === 'columns'}<rect x="3" y="4" width="18" height="16" rx="2" /><path d="M9 4v16M15 4v16" />
	{:else if name === 'right'}<path d="M9 5l7 7-7 7" />
	{:else if name === 'back'}<path d="M15 5l-7 7 7 7" />
	{:else if name === 'pencil'}<path d="M4 20l1-4L16 5l3 3L8 19z" />
	{:else if name === 'flow'}<path d="M3 6c9 0 9 6 18 6M3 18c9 0 9-6 18-6" />
	{:else if name === 'devices'}<rect x="3" y="4" width="18" height="12" rx="2" /><path d="M8 20h8" />
	{:else if name === 'bell'}<path d="M6 16V11a6 6 0 0 1 12 0v5l2 2H4z" /><path d="M10 21h4" />
	{:else if name === 'settings'}<path d="M4 7h9M19 7h1M4 17h1M11 17h9" /><circle cx="16" cy="7" r="2.5" /><circle cx="8" cy="17" r="2.5" />
	{:else if name === 'grip'}<path d="M9 5v.1M15 5v.1M9 12v.1M15 12v.1M9 19v.1M15 19v.1" stroke-width="3.4" />
	{:else if name === 'speaker'}<rect x="5" y="2.5" width="14" height="19" rx="2.5" /><circle cx="12" cy="14.5" r="3.5" /><path d="M12 6.8v.1" />
	{:else if name === 'tv'}<rect x="2.5" y="4" width="19" height="13" rx="2" /><path d="M8 21h8" />
	{:else if name === 'player'}<circle cx="12" cy="12" r="9.5" /><path d="M10 8.3l5.8 3.7-5.8 3.7z" />
	{:else if name === 'console'}<rect x="2.5" y="7" width="19" height="11" rx="5" /><path d="M8 10.5v4M6 12.5h4M15 14v.1M17.5 11v.1" />
	{:else if name === 'appliance'}<rect x="4" y="2.5" width="16" height="19" rx="2" /><circle cx="12" cy="14" r="4" /><path d="M8 6.3v.1M12 6.3h4" />
	{:else if name === 'camera'}<rect x="2.5" y="6.5" width="13" height="11" rx="2" /><path d="M15.5 11l6-3.2v8.4l-6-3.2" />
	{:else if name === 'network'}<rect x="2.5" y="13.5" width="19" height="7" rx="2" /><path d="M7 17v.1M11 17v.1M12 13.5V10M8.8 7.2a4.6 4.6 0 0 1 6.4 0M6 4.2a8.6 8.6 0 0 1 12 0" />
	{:else if name === 'thing'}<rect x="6.5" y="6.5" width="11" height="11" rx="2" /><path d="M10 2.5v4M14 2.5v4M10 17.5v4M14 17.5v4M2.5 10h4M2.5 14h4M17.5 10h4M17.5 14h4" />
	{:else if name === 'server'}<rect x="3" y="3.5" width="18" height="7" rx="2" /><rect x="3" y="13.5" width="18" height="7" rx="2" /><path d="M7 7v.1M7 17v.1" />
	{:else if name === 'computer'}<rect x="4.5" y="4.5" width="15" height="11" rx="2" /><path d="M2 19.5h20" />
	{:else if name === 'phone'}<rect x="6.5" y="2.5" width="11" height="19" rx="2.5" /><path d="M11 18h2" />
	{:else if name === 'guest'}<circle cx="12" cy="8" r="4.2" /><path d="M4 21a8 8 0 0 1 16 0" />
	{:else if name === 'unknown'}<circle cx="12" cy="12" r="9.5" /><path d="M9.3 9.4a2.8 2.8 0 1 1 4.1 2.5c-1 .5-1.4 1.1-1.4 2M12 17v.1" />
	{:else}<path d="M5 12l5 5 9-10" />{/if}
</svg>
