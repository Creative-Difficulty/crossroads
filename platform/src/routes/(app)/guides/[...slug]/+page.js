import { error } from '@sveltejs/kit';
import { findDoc, render } from '#lib/docs.js';

export function load({ params }) {
	const doc = findDoc(params.slug);
	if (!doc) error(404, 'Not found');
	return { title: doc.title, html: render(doc.body) };
}
