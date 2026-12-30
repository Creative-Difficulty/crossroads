// The shapes a ticket can be punched with, drawn on a 24 by 24 square. The
// backend keeps the same list (api/onboarding.go).
const petals = [0, 72, 144, 216, 288]
	.map((deg) => {
		const a = ((deg - 90) * Math.PI) / 180;
		const x = 12 + 6.4 * Math.cos(a), y = 12 + 6.4 * Math.sin(a);
		return `M${(x - 4.7).toFixed(2)} ${y.toFixed(2)}a4.7 4.7 0 1 0 9.4 0a4.7 4.7 0 1 0-9.4 0z`;
	})
	.join('');

export const PUNCHES = {
	star: { label: 'Star', path: 'M12 1.6l3.1 6.7 7.3.9-5.4 5 1.4 7.2L12 17.8l-6.4 3.6L7 14.2l-5.4-5 7.3-.9z' },
	heart: { label: 'Heart', path: 'M12 21.6C5 16.2 1.8 12.5 1.8 8.3c0-3.2 2.4-5.6 5.4-5.6 2 0 3.8 1.1 4.8 2.8 1-1.7 2.8-2.8 4.8-2.8 3 0 5.4 2.4 5.4 5.6 0 4.2-3.2 7.9-10.2 13.3z' },
	bolt: { label: 'Lightning', path: 'M14.5 1L4 13.6h6.4L8.6 23 20 9.6h-7.2z' },
	moon: { label: 'Moon', path: 'M14.5 1.9A10.3 10.3 0 1 0 22 16.6 9.2 9.2 0 0 1 14.5 1.9z' },
	flower: { label: 'Flower', path: petals + 'M7 12a5 5 0 1 0 10 0a5 5 0 1 0-10 0z' },
	cat: { label: 'Cat', path: 'M3.4 2.2l5.4 4a12 12 0 0 1 6.4 0l5.4-4v11a8.6 8.6 0 0 1-17.2 0z' }
};

/** A punch's shape as an image a CSS mask can use. */
export const punchMask = (id) =>
	`url("data:image/svg+xml,${encodeURIComponent(`<svg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24'><path d='${PUNCHES[id].path}'/></svg>`)}")`;

// The setup steps, in the order the backend sends them, and what their spot
// on the ticket says.
export const SPOTS = { slack: 'Slack', hackatime: 'Hours', project: 'Project', link: 'Link', profile: 'Seat' };
