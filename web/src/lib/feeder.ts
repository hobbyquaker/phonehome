import type { Feeder } from './api';
import { ago } from './format';

/** The state of the feeder in words. */
export function feederText(f: Feeder): string {
	switch (f.state) {
		case 'never':
			return 'Der Zähler auf dem Router hat sich noch nie gemeldet.';
		case 'late':
			return `Der Zähler auf dem Router meldet sich nicht mehr, zuletzt ${ago(f.at)}.`;
		case 'not_counting':
			return 'Der Router zählt keine Bytes: nf_conntrack_acct ist ausgeschaltet. Fehlende Zahlen heißen hier nicht, dass nichts gesendet wurde.';
		case 'error':
			return 'Der Zähler auf dem Router läuft, meldet aber einen Fehler.';
	}
	const s = f.status;
	if (f.clock) return 'Daten kommen, aber die Uhren von Router und Server gehen weit auseinander.';
	if (s.skipped || s.aborted) return `Daten von ${ago(f.at)}, unvollständig: Die Tabelle der Verbindungen ist gerade zu groß.`;
	if (s.lost_reports) return `Daten von ${ago(f.at)}, mit einer Lücke: Der Server war zu lange nicht erreichbar.`;
	return `zählt, Daten ${ago(f.at)}`;
}
