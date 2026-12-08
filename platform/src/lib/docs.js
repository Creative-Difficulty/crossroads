// The docs: Markdown files under src/content/docs/<section>/, each starting
// with its title:
//
//   ---
//   title: "Shipping Your Hardware Project"
//   ---
//
// The layout matches the Starlight content collections in Hack Club's
// hardware-docs repo, so its files can be copied over with few changes (their
// other frontmatter, like sidebar.order, is ignored).
import { Marked } from 'marked';

// The sidebar, in order: FAQ, then these sections, each with its pages by file
// name. Only pages listed here exist: add a new guide to its section, and a
// new folder as a new section. src/content/docs/hardware/shipping-design.md is
// /guides/hardware/shipping-design.
const SECTIONS = [
	{ dir: 'hardware', title: 'Hardware', pages: ['getting-started', 'journaling', 'shipping-design'] }
];

const files = import.meta.glob('/src/content/docs/**/*.md', { query: '?raw', import: 'default', eager: true });

// A page listed without its file fails the build instead of leaving a dead link.
const sections = SECTIONS.map(({ dir, title, pages }) => ({
	title,
	pages: pages.map((page) => {
		const slug = `${dir}/${page}`;
		const raw = files[`/src/content/docs/${slug}.md`];
		if (raw === undefined) throw new Error(`#lib/docs.js lists ${slug}, but there's no src/content/docs/${slug}.md`);
		const { data, body } = frontmatter(raw);
		return { slug, href: '/guides/' + slug, title: data.title ?? slug, body };
	})
}));

// What the sidebar shows: FAQ (a Svelte page, routes/(app)/guides/+page.svelte),
// then the sections.
export const nav = [
	{ href: '/guides', title: 'FAQ' },
	...sections.map(({ title, pages }) => ({ title, pages: pages.map(({ href, title }) => ({ href, title })) }))
];

const docs = sections.flatMap((s) => s.pages);
export const findDoc = (slug) => docs.find((d) => d.slug === slug);

// The Markdown is ours, checked into the repo, so its HTML is trusted.
const marked = new Marked({
	renderer: {
		// Links off the platform open in a new tab.
		link({ href, title, tokens }) {
			if (!/^https?:\/\//.test(href)) return false;
			return `<a href="${attr(href)}"${title ? ` title="${attr(title)}"` : ''} target="_blank" rel="noreferrer">${this.parser.parseInline(tokens)}</a>`;
		},
		image({ href, title, text }) {
			return `<img src="${attr(href)}" alt="${attr(text)}"${title ? ` title="${attr(title)}"` : ''} loading="lazy">`;
		}
	}
});

export const render = (body) => marked.parse(body);

const attr = (s) => s.replace(/&/g, '&amp;').replace(/"/g, '&quot;').replace(/</g, '&lt;');

// Just enough YAML for frontmatter: top-level `key: value` lines. Quotes
// around a value are dropped; nested keys (like sidebar.order) are skipped.
function frontmatter(raw) {
	const m = raw.match(/^---\r?\n([\s\S]*?)\r?\n---\r?\n?/);
	if (!m) return { data: {}, body: raw };
	const data = {};
	for (const line of m[1].split(/\r?\n/)) {
		const kv = line.match(/^([\w-]+):\s*(.+)$/);
		if (kv) data[kv[1]] = kv[2].replace(/^(["'])(.*)\1$/, '$2');
	}
	return { data, body: raw.slice(m[0].length) };
}
