import { t } from './text';
import type { Feeder } from './api';
import { ago } from './format';

/** The state of the feeder in words. */
export function feederText(f: Feeder): string {
	switch (f.state) {
		case 'never':
			return t.feeder.never;
		case 'late':
			return t.feeder.late(ago(f.at));
		case 'not_counting':
			return t.feeder.notCounting;
		case 'error':
			return t.feeder.error;
	}
	const s = f.status;
	if (f.clock) return t.feeder.clock;
	if (s.skipped || s.aborted) return t.feeder.tooLarge(ago(f.at));
	if (s.lost_reports) return t.feeder.gap(ago(f.at));
	return t.feeder.ok(ago(f.at));
}
