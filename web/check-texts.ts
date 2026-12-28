// Checks the texts of the page (src/lib/text): both languages complete, nothing unused, and no text written anywhere else.
//   node check-texts.ts
// The parser of Svelte reads the components, so a word in the markup, in an attribute or in a string is found where it stands.
import { readdirSync, readFileSync } from 'node:fs';
import { join, relative } from 'node:path';
import { fileURLToPath } from 'node:url';
import { parse } from 'svelte/compiler';
import { de } from './src/lib/text/de.ts';
import { en } from './src/lib/text/en.ts';

const src = join(fileURLToPath(new URL('.', import.meta.url)), 'src');
const bad: string[] = [];

type Leaves = Map<string, string>;
const words = (f: (...a: unknown[]) => string) => f('A', 'B', 'C', 'D'); // a function counts by what it writes
function leaves(o: object, path = '', out: Leaves = new Map()): Leaves {
	for (const [k, v] of Object.entries(o)) {
		const at = path ? `${path}.${k}` : k;
		if (typeof v === 'string') out.set(at, v);
		else if (typeof v === 'function') out.set(at, words(v));
		else leaves(v, at, out);
	}
	return out;
}

/** The same in both languages, and meant so. */
const same = new Set(['Name', 'Laptop / Computer', 'Server', 'DNS', 'MQTT', 'SSH', 'Telnet', 'NetBox', 'Token', 'Version']);
export function compare(a: Leaves, b: Leaves): string[] {
	const out: string[] = [];
	for (const k of a.keys()) if (!b.has(k)) out.push(`${k} is missing in English`);
	for (const [k, v] of b) {
		if (!a.has(k)) out.push(`${k} is missing in German`);
		else if (v === a.get(k) && /\p{L}{2}/u.test(v) && !same.has(v)) out.push(`${k} is the same in both languages: ${v}`);
		if (!v.trim()) out.push(`${k} is empty`);
		if (/[äöüÄÖÜß„]|\b(nicht|und|oder|der|das|ist|Gerät)\b/.test(v)) out.push(`${k} has German in English: ${v}`);
	}
	return out;
}

const files = (readdirSync(src, { recursive: true }) as string[]).filter((f) => /\.(svelte|ts)$/.test(f) && !/^lib.text.(de|en)\.ts$/.test(f));

/** Words that are names, not text. */
const names = /^(phonehome|NetBox|Pushover|English|Deutsch|MB|ms|PH_[A-Z_]+…|-----BEGIN CERTIFICATE-----|https:\/\/netbox\.example\.org)$/;
const letters = /\p{L}{2}/u;
/** Does a string of the program look like something a person reads? Names of classes, keys and addresses do not. */
const prose = (s: string, w = s.trim()) => letters.test(w) && !names.test(w) && !w.startsWith('(prefers-') && !w.startsWith('curl ') && (/[äöüÄÖÜß„“”…]/.test(w) || /(^|[\s(])\p{Lu}\p{Ll}+ \p{L}/u.test(w) || /\p{L}{2,}[.,:!?]? \p{L}{2,}/u.test(w) || /^\p{Lu}\p{Ll}{2,}[.!?]?$/u.test(w));
/** Attributes a person sees or hears. */
const shown = new Set(['title', 'label', 'placeholder', 'alt', 'aria-label', 'hint']);
const code = new Set(['Escape', 'Tab', 'Home', 'End', 'Bearer']);

interface Node {
	type: string;
	start: number;
	[k: string]: unknown;
}
export function hardcoded(source: string): { at: number; text: string }[] {
	const out: { at: number; text: string }[] = [];
	const visit = (n: unknown, attribute = '') => {
		if (Array.isArray(n)) return n.forEach((x) => visit(x, attribute));
		if (!n || typeof n !== 'object' || typeof (n as Node).type !== 'string') return;
		const x = n as Node;
		const say = (text: string) => out.push({ at: x.start, text: text.trim() });
		switch (x.type) {
			case 'Comment':
			case 'ImportDeclaration':
			case 'TSLiteralType':
			case 'StyleSheet':
				return;
			case 'Text': {
				const text = String(x.data);
				// In the markup every word counts, in an attribute only what somebody gets to see.
				const seen = attribute === '' ? text.split(/[\s(),.]+/).some((w) => letters.test(w) && !names.test(w) && !names.test(w + '…')) : shown.has(attribute) && letters.test(text) && !names.test(text);
				if (seen) say(text);
				return;
			}
			case 'Attribute':
				return visit(x.value, String(x.name));
			case 'StyleDirective':
				return visit(x.value, 'style');
			case 'BinaryExpression': // what is compared is not shown
				visit(x.left, 'compared');
				return visit(x.right, 'compared');
			case 'Property': {
				const key = String((x.key as { name?: string }).name ?? '');
				return visit(x.value, shown.has(key) || key === 'cls' ? key : attribute);
			}
			case 'Literal':
				if (typeof x.value === 'string' && attribute !== 'class' && attribute !== 'cls' && !code.has(x.value) && (prose(x.value) || (shown.has(attribute) && letters.test(x.value) && !names.test(x.value)))) say(x.value);
				return;
			case 'TemplateElement': {
				const text = String((x.value as { cooked: string }).cooked);
				if (attribute !== 'class' && prose(text)) say(text);
				return;
			}
		}
		for (const [k, v] of Object.entries(x)) if (k !== 'metadata' && k !== 'loc') visit(v, attribute);
	};
	const ast = parse(source, { modern: true }) as unknown as { fragment: Node; instance: { content: Node } | null; module: { content: Node } | null };
	visit(ast.fragment);
	visit(ast.instance?.content);
	visit(ast.module?.content);
	return out;
}

/** Which texts the program names: `t.a.b` stands for itself and, where it is a list, for all below it. */
export function used(sources: string[], keys: Iterable<string>): string[] {
	const named = new Set(sources.flatMap((s) => [...s.matchAll(/\bt\.(\w+(?:\.\w+)*)/g)].map((m) => m[1])));
	return [...keys].filter((k) => {
		const parts = k.split('.');
		for (let i = 2; i <= parts.length; i++) if (named.has(parts.slice(0, i).join('.')) || [...named].some((n) => n.startsWith(parts.slice(0, i).join('.') + '.') && i === parts.length)) return false;
		return !named.has(parts[0]); // t.kinds
	});
}

// The check checks itself first: these have to be found, and these not.
const wrong = [`<p>Hallo</p>`, `<p>{x} devices</p>`, `<a title="Back to it">{x}</a>`, `<A label={y ? 'Zurück' : t.a.b} />`, `<script lang="ts">const a = \`noch \${n} Tage\`;</script>`, `<script lang="ts">const a = 'Der Server';</script>`, `<b>{x ? 'Offen' : ''}</b>`];
const right = [`<p class="big red">{t.a.b}</p>`, `<i class={x ? 'btn pri' : 'btn'}></i>`, `<script lang="ts">import a from 'x y'; const b = 'device-columns';</script>`, `<h2>NetBox</h2>`, `<p>{a} · {b}, –</p>`];
for (const s of wrong) if (!hardcoded(s).length) bad.push(`the check no longer finds the text in ${s}`);
for (const s of right) if (hardcoded(s).length) bad.push(`the check finds text in ${s}`);
if (used(['t.a.b'], ['a.b', 'a.c']).join() !== 'a.c' || used(['t.a.list[k]'], ['a.list.x', 'a.other']).join() !== 'a.other') bad.push('the check no longer finds what is unused');

const german = leaves(de), english = leaves(en);
bad.push(...compare(german, english));
const sources = files.map((f) => readFileSync(join(src, f), 'utf8'));
bad.push(...used(sources, german.keys()).map((k) => `${k} is not used`));
files.forEach((f, i) => {
	const s = f.endsWith('.ts') ? `<script lang="ts">${sources[i]}\n</script>` : sources[i];
	const before = f.endsWith('.ts') ? '<script lang="ts">'.length : 0;
	for (const x of hardcoded(s)) bad.push(`src/${relative('.', f)}:${s.slice(before, x.at).split('\n').length}: text outside of src/lib/text: ${x.text}`);
});

if (bad.length) {
	console.error(bad.join('\n'));
	process.exit(1);
}
console.log(`texts: ${german.size} in German and English, all used, none elsewhere`);
