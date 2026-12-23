<script>
	// Writing in Markdown, the way Hack Club's Fallout journal editor does it:
	// a toolbar and keys put in its syntax (markdownEdits.js), Preview shows it
	// as the journal will, and pictures and videos pasted, dropped or picked
	// upload with a line in the writing that says how far they've got, then
	// take its place. Under the writing, its attachments, each with an × to
	// take it out; removed lists what was taken out, for the form to delete once
	// it's saved.
	import Bold from '@lucide/svelte/icons/bold';
	import Heading from '@lucide/svelte/icons/heading';
	import ImagePlus from '@lucide/svelte/icons/image-plus';
	import Italic from '@lucide/svelte/icons/italic';
	import Link from '@lucide/svelte/icons/link';
	import List from '@lucide/svelte/icons/list';
	import ListOrdered from '@lucide/svelte/icons/list-ordered';
	import Maximize from '@lucide/svelte/icons/maximize-2';
	import Minimize from '@lucide/svelte/icons/minimize-2';
	import Paperclip from '@lucide/svelte/icons/paperclip';
	import Quote from '@lucide/svelte/icons/quote';
	import SquareCode from '@lucide/svelte/icons/square-code';
	import X from '@lucide/svelte/icons/x';
	import { tick } from 'svelte';
	import { uploadImage } from './api.js';
	import * as edit from './markdownEdits.js';
	import Markdown from './Markdown.svelte';

	let { labelledby, value = $bindable(''), onError, placeholder = '', uploading = $bindable(0), removed = $bindable([]) } = $props();

	let textarea = $state();
	let fileInput = $state();
	let tab = $state('write');
	let fullscreen = $state(false);
	let dragging = $state(false);

	// What the backend takes (backend/uploads).
	const TYPES = ['image/png', 'image/jpeg', 'image/gif', 'image/webp', 'video/mp4'];
	const MAX_BYTES = 20 * 1024 * 1024;
	const isVideo = (url) => /\.mp4(?:[?#]|$)/i.test(url);

	// Applies an edit to the whole text through the browser, so ⌘Z undoes it.
	function apply(fn, ...args) {
		const result = fn(value, textarea.selectionStart, textarea.selectionEnd, ...args);
		textarea.focus();
		textarea.setSelectionRange(0, value.length);
		if (!document.execCommand('insertText', false, result.value)) textarea.value = result.value;
		value = textarea.value;
		textarea.setSelectionRange(result.start, result.end);
	}

	const tools = [
		[
			{ label: 'Bold', key: 'b', icon: Bold, run: () => apply(edit.wrap, '**') },
			{ label: 'Heading', icon: Heading, run: () => apply(edit.prefixLines, '### ') },
			{ label: 'Italic', key: 'i', icon: Italic, run: () => apply(edit.wrap, '_') }
		],
		[
			{ label: 'Quote', icon: Quote, run: () => apply(edit.prefixLines, '> ') },
			{ label: 'Code block', key: 'e', icon: SquareCode, run: () => apply(edit.codeBlock) },
			{ label: 'Link', key: 'k', icon: Link, run: () => apply(edit.link) }
		],
		[
			{ label: 'Add pictures or videos', icon: ImagePlus, run: () => fileInput.click() },
			{ label: 'Bulleted list', icon: List, run: () => apply(edit.prefixLines, '- ') },
			{ label: 'Numbered list', icon: ListOrdered, run: () => apply(edit.prefixLines) }
		]
	];
	const mod = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform) ? '⌘' : 'Ctrl+';

	function onKeydown(e) {
		if (e.isComposing) return;
		// Tab indents only in a list item that can go further in (or out, with
		// Shift); elsewhere it moves on, as it should.
		if (e.key === 'Tab' && edit.inListItem(value, textarea.selectionStart) && edit.indent(value, textarea.selectionStart, textarea.selectionEnd, e.shiftKey)) {
			e.preventDefault();
			return apply(edit.indent, e.shiftKey);
		}
		if (e.key === 'Enter' && !e.shiftKey && edit.continueList(value, textarea.selectionStart, textarea.selectionEnd)) {
			e.preventDefault();
			return apply(edit.continueList);
		}
		const tool = (e.metaKey || e.ctrlKey) && tools.flat().find((t) => t.key === e.key.toLowerCase());
		if (tool) {
			e.preventDefault();
			tool.run();
		}
	}

	// Swaps the <!-- … --> line that starts with mark for text, without moving
	// the cursor, wherever it is by then.
	async function swap(mark, text) {
		const at = value.indexOf(mark);
		if (at < 0 || !textarea) return; // taken out, or the editor's closed
		const end = value.indexOf('-->', at) + 3;
		const { selectionStart: s, selectionEnd: e } = textarea;
		const moved = (pos) => (pos > at ? pos + text.length - (end - at) : pos);
		value = value.slice(0, at) + text + value.slice(end);
		await tick();
		textarea.setSelectionRange(moved(s), moved(e));
	}

	// Each file gets a line at the end saying it's uploading, swapped for it
	// once it's up. One that can't be added gets a line there saying why.
	async function addFiles(files) {
		for (const file of files) {
			// Without what would end the picture's alt text or its line's comment early.
			const name = file.name.replace(/[[\]`<>]/g, '');
			const why = !TYPES.includes(file.type) ? 'is not a supported file' : file.size > MAX_BYTES ? 'is too big: the limit is 20 MB' : '';
			const mark = `<!-- ${why ? `${name} ${why}` : `Uploading ${name} (${edit.fileSize(file.size)})...`}`;
			const { selectionStart: s, selectionEnd: e } = textarea;
			value += `${value && !value.endsWith('\n') ? '\n' : ''}${mark} -->\n`;
			await tick();
			textarea.setSelectionRange(s, e);
			if (why) continue;
			uploading += 1;
			uploadImage(file)
				.then((url) => swap(mark, `![${name}](${url})`))
				.catch((error) => {
					swap(mark, `<!-- Upload failed: ${name} -->`);
					onError?.(error.message);
				})
				.finally(() => (uploading -= 1));
		}
	}

	function paste(e) {
		// Pasted files are taken like dropped ones, so one that can't be added
		// gets its line too.
		const files = Array.from(e.clipboardData?.items ?? [])
			.filter((item) => item.kind === 'file')
			.map((item) => item.getAsFile())
			.filter(Boolean);
		// Word and Excel put a picture of the text next to it: that's text.
		const written = ['text/html', 'text/plain'].every((type) => e.clipboardData?.getData(type).trim());
		if (files.length && !written) {
			e.preventDefault();
			return addFiles(files);
		}
		// A link pasted over selected text links it, but not over the "url" the
		// Link button left selected.
		const url = e.clipboardData?.getData('text/plain').trim();
		if (textarea.selectionStart !== textarea.selectionEnd && !value.slice(0, textarea.selectionStart).endsWith('](') && /^https?:\/\/\S+$/.test(url)) {
			e.preventDefault();
			apply((v, s, end) => ({ value: `${v.slice(0, s)}[${v.slice(s, end)}](${url})${v.slice(end)}`, start: s + 1, end: end + 1 }));
		}
	}

	// The pictures and videos in the writing, once each, named by their alt
	// text (the file's name when it was uploaded here).
	const attachments = $derived([...new Map(Array.from(value.matchAll(/!\[([^\]]*)\]\((https?:\/\/[^)\s]+)\)/g), (m) => [m[2], m[1] || m[2].split('/').pop()])).entries()]);

	// Takes an attachment out of the writing, with the line it leaves empty.
	// It's deleted when the entry is saved, so Cancel keeps it.
	function remove(url) {
		if (!confirm(`Take this ${isVideo(url) ? 'video' : 'picture'} out? It's deleted when you save.`)) return;
		const picture = /!\[[^\]]*\]\(([^)\s]+)\)/g;
		value = value
			.split('\n')
			.flatMap((line) => {
				const left = line.replace(picture, (md, src) => (src === url ? '' : md));
				return left !== line && !left.trim() ? [] : [left];
			})
			.join('\n');
		removed = [...removed, url];
	}
</script>

<svelte:window onkeydown={(e) => fullscreen && e.key === 'Escape' && (fullscreen = false)} />

<div
	role="presentation"
	class="editor"
	class:fullscreen
	onfocusout={(e) => {
		// Tabbed out of it: don't leave them in the form it covers.
		if (e.relatedTarget && !e.currentTarget.contains(e.relatedTarget)) fullscreen = false;
	}}
	ondragover={(e) => {
		if (tab !== 'write' || !e.dataTransfer?.types.includes('Files')) return;
		e.preventDefault();
		dragging = true;
	}}
	ondragleave={(e) => {
		if (!e.currentTarget.contains(e.relatedTarget)) dragging = false;
	}}
	ondrop={(e) => {
		dragging = false;
		if (tab !== 'write' || !e.dataTransfer?.files?.length) return;
		e.preventDefault();
		addFiles([...e.dataTransfer.files]);
	}}
>
	<div class="toolbar">
		{#each tools as group, i (i)}
			{#if i > 0}<span class="divider" aria-hidden="true"></span>{/if}
			{#each group as tool (tool.label)}
				<button type="button" class="tool" aria-label={tool.label} title={tool.key ? `${tool.label} (${mod}${tool.key.toUpperCase()})` : tool.label} disabled={tab !== 'write'} onclick={tool.run}>
					<tool.icon size={18} strokeWidth={2.4} />
				</button>
			{/each}
		{/each}
		<div class="tabs" role="group" aria-label="Write or preview">
			<button type="button" class="tool-text" aria-pressed={tab === 'write'} onclick={() => (tab = 'write')}>Write</button>
			<button type="button" class="tool-text" aria-pressed={tab === 'preview'} onclick={() => (tab = 'preview')}>Preview</button>
		</div>
	</div>

	<!-- Hidden, not removed, in Preview, so the cursor and undo history stay. -->
	<textarea
		bind:this={textarea}
		bind:value
		aria-labelledby={labelledby}
		{placeholder}
		hidden={tab !== 'write'}
		onkeydown={onKeydown}
		onpaste={paste}
	></textarea>
	{#if tab === 'preview'}
		<div class="preview"><Markdown source={value} empty="Nothing to preview." /></div>
	{/if}

	{#if attachments.length}
		<ul class="attachments" aria-label="Pictures and videos in this entry">
			{#each attachments as [url, name] (url)}
				{@const what = isVideo(url) ? 'video' : 'picture'}
				<li>
					{#if what === 'video'}<video src={url} preload="metadata" muted></video>{:else}<img src={url} alt="" loading="lazy" />{/if}
					<button type="button" class="remove" aria-label="Remove {what} {name}" title="Remove this {what}" onclick={() => remove(url)}><X size={16} strokeWidth={3} /></button>
				</li>
			{/each}
		</ul>
	{/if}

	<div class="footer">
		<button type="button" class="tool-text hint" onclick={() => fileInput.click()}><Paperclip size={18} /> Paste, click, or drop pictures and videos (up to 20 MB)</button>
		<span class="counts"><span aria-live="polite">{uploading > 1 ? `Uploading ${uploading} attachments… · ` : uploading ? 'Uploading… · ' : ''}</span>{value.length} characters · {attachments.length} {attachments.length === 1 ? 'attachment' : 'attachments'}</span>
		<button type="button" class="tool" aria-label={fullscreen ? 'Leave fullscreen' : 'Fullscreen'} title={fullscreen ? 'Leave fullscreen (Esc)' : 'Fullscreen'} onclick={() => (fullscreen = !fullscreen)}>
			{#if fullscreen}<Minimize size={18} />{:else}<Maximize size={18} />{/if}
		</button>
	</div>

	<input
		bind:this={fileInput}
		type="file"
		accept={TYPES.join(',')}
		multiple
		hidden
		onchange={(e) => {
			const input = e.currentTarget;
			// A copy: clearing the input below empties its list.
			if (input.files?.length) addFiles([...input.files]);
			input.value = '';
		}}
	/>
	{#if dragging}<div class="drop">Drop pictures or videos to add them</div>{/if}
</div>

<style>
	/* One box, like app.css's inputs: the toolbar, the writing (or the
	   preview), its attachments, and a footer. --pad lines the writing, and the
	   icons 8px inside their buttons, up with the form's fields (app.css .field). */
	.editor { --pad: 24px; position: relative; display: flex; flex-direction: column; background: var(--navy-deep); box-shadow: inset 0 0 0 1px var(--navy); }
	.editor.fullscreen { position: fixed; inset: 0; z-index: 60; overflow-y: auto; } /* a phone held sideways is shorter than it */
	@media (max-width: 820px) { .editor { --pad: 16px; } }

	/* On a phone each row wraps rather than squeezing its buttons. */
	.toolbar, .footer { display: flex; flex-wrap: wrap; align-items: center; gap: 2px; padding: 6px calc(var(--pad) - 8px); }
	.toolbar { border-bottom: 1px solid var(--navy); }
	.footer { border-top: 1px solid var(--navy); }
	.tool, .tool-text { display: flex; align-items: center; justify-content: center; gap: 6px; height: 34px; padding: 0; font: inherit; font-size: 20px; color: var(--muted); background: none; border: 0; border-radius: 8px; cursor: pointer; }
	.tool { flex: none; width: 34px; }
	.tool-text { padding: 0 10px; white-space: nowrap; }
	.hint { height: auto; min-height: 34px; text-align: left; white-space: normal; }
	.tool:hover:not(:disabled), .tool-text:hover, .tool-text[aria-pressed='true'] { color: var(--text); background: var(--navy); }
	.tool:disabled { opacity: 0.5; }
	.divider { width: 1px; height: 22px; margin: 0 6px; background: var(--navy); }
	.tabs { display: flex; gap: 2px; margin: 0 0 0 auto; } /* not app.css's tabs' margin */
	.counts { margin-left: auto; padding: 0 8px; font-size: 20px; color: var(--muted); }
	@media (max-width: 820px) { .counts { font-size: 17px; } }

	/* The box draws the input, so the textarea inside doesn't draw its own. No
	   display here: it would undo hidden, which Preview uses. Markdown is
	   written in a monospaced font, like GitHub's editor, so its marks (-, *,
	   #) stand out; the site's serif slants them. The preview uses the site's. */
	textarea {
		flex: 1; vertical-align: top; min-height: 240px; padding: 14px var(--pad);
		font: 18px/1.5 ui-monospace, 'SF Mono', Menlo, monospace; font-size-adjust: none;
		background: none; box-shadow: none; border-radius: 0;
	}
	.preview { flex: 1; min-height: 240px; padding: 14px var(--pad); font-size: 26px; overflow-y: auto; }

	.attachments { display: flex; flex-wrap: wrap; gap: 10px; margin: 0; padding: 12px var(--pad); list-style: none; border-top: 1px solid var(--navy); }
	.attachments li { position: relative; }
	.attachments :is(img, video) { display: block; width: 88px; height: 88px; object-fit: cover; border-radius: 8px; }
	.remove { position: absolute; top: -8px; right: -8px; display: grid; place-items: center; width: 26px; height: 26px; padding: 0; color: var(--text); background: var(--navy-edge); border: 0; border-radius: 50%; cursor: pointer; }
	.remove:hover { background: var(--danger); }

	.drop { position: absolute; inset: 6px; display: grid; place-items: center; font-size: 24px; pointer-events: none; background: rgb(19 24 40 / 0.85); border: 2px dashed var(--navy-edge); border-radius: 8px; }
</style>
