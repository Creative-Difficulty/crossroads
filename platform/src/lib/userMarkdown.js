// Markdown people write (journal entries), and GitHub's rendering of a
// JOURNAL.md, made safe to put on a page by DOMPurify: no scripts, event
// handlers or javascript: links, and nothing that restyles the page around it
// (<style>, style="", and in an entry <svg>, which can draw over the page, and
// class="", which would take the site's own styles), opens over it (<dialog>,
// popovers), plays by itself or works as a form. A JOURNAL.md keeps its classes: GitHub
// strips the writer's, and its rendering needs its own (markdown-body,
// headings, task lists, code). The one input kept is a task list's
// checkbox, which can't be ticked. Links open in a new tab. A "picture" in an
// entry that's an MP4 is a video, which the browser streams. A JOURNAL.md's
// links into its repo, as written (photos/a.png), go to the repo at its commit.
// #lib/docs.js renders the docs, which are ours and trusted.
import { Marked } from 'marked';
import DOMPurify from 'dompurify';

const marked = new Marked({
	renderer: {
		image({ href, text }) {
			if (!/\.mp4(?:[?#]|$)/i.test(href)) return false; // marked's own <img>
			const esc = (s) => s.replace(/[&<>"]/g, (c) => `&#${c.charCodeAt(0)};`);
			return `<video src="${esc(href)}" controls preload="metadata" playsinline aria-label="${esc(text)}"></video>`;
		}
	}
});

DOMPurify.addHook('afterSanitizeAttributes', (node, _, { repo }) => {
	for (const name of ['src', 'href']) {
		const link = node.getAttribute(name);
		if (repo && link && !/^([a-z][a-z0-9+.-]*:|\/\/|#)/i.test(link)) node.setAttribute(name, repo[name] + link.replace(/^(\.\/|\/)+/, ''));
		// GitHub prefixes a heading's id, and its own script follows #links to it.
		else if (repo && name === 'href' && link?.startsWith('#') && !link.startsWith('#user-content-')) node.setAttribute(name, '#user-content-' + link.slice(1));
	}
	if (node.tagName === 'A' && !node.getAttribute('href')?.startsWith('#')) node.setAttribute('target', '_blank'), node.setAttribute('rel', 'noreferrer nofollow');
	if (node.tagName === 'IMG') node.setAttribute('loading', 'lazy');
	if (node.tagName === 'INPUT') {
		if (node.getAttribute('type')?.toLowerCase() === 'checkbox') node.setAttribute('disabled', '');
		else node.remove();
	}
});

// sanitize makes html safe. repo, for a repo's file: {src, href}, the URLs
// that pictures and links in it are relative to.
export const sanitize = (html, repo) =>
	DOMPurify.sanitize(html, {
		ADD_ATTR: ['target', 'playsinline'],
		FORBID_TAGS: ['style', 'dialog', 'form', 'button', 'textarea', 'select', 'option', 'optgroup', ...(repo ? [] : ['svg', 'math'])],
		FORBID_ATTR: ['style', 'popover', 'popovertarget', 'popovertargetaction', 'autoplay', ...(repo ? [] : ['class'])],
		repo // for the hook above
	});

// Writing marked can't take (thousands of nested quotes) shows as it was typed.
export function renderUser(markdown) {
	try {
		return sanitize(marked.parse(markdown));
	} catch {
		const pre = document.createElement('pre');
		pre.textContent = markdown;
		return pre.outerHTML;
	}
}
