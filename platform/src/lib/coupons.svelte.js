// Discount stamps on shop items (backend/api/coupons.go), for the shop and
// the Emporium. One stuck on an item takes 10% off the next time you buy it.
// Drag one from the stamp box onto an item, or pick one in the box and then
// the item; peel it off the item to put it back. An item a stamp can go on
// right now carries data-coupon-item with its id: that's how a drop finds it.
import { api, get, peek } from './api.js';
import { rail } from './rail.svelte.js';

// What a discount stamp can go on, as the backend decides it: never the rail
// pass or its price lock, and not what admins unticked.
export const takesCoupons = (item) => item.takes_coupons;

// price less the 10% a discount stamp stuck on item takes off, rounded down
// but never free, as the backend does it (api/sale.go percentOff). On a
// grant, it's off the whole order.
export const couponPrice = (item, price) => (item.coupon ? Math.max(Math.floor((price * (100 - item.coupon.percent)) / 100), 1) : price);

// Wide enough for the open box to sit beside the items instead of on them,
// as on a project's page.
const BOX_CLEAR_WIDTH = 1900;

export class Coupons {
	stamps = $state(peek('/special-stamps') ?? []);
	// The discount stamps in the box, and all the unused ones, stuck or not.
	inBox = $derived(this.stamps.filter((s) => s.type.effect === 'shop_discount' && !s.shop_item_id && !s.order_id));
	unused = $derived(this.stamps.filter((s) => s.type.effect === 'shop_discount' && !s.order_id));
	open = $state(false);
	drag = $state(null); // { stamp, cx, cy, sx, sy, moved, over } while one's dragged out of the box
	picking = $state(null); // a stamp picked in the box, waiting for an item
	busy = $state(false);
	error = $state('');
	#touched = false;

	// onchange reloads the items, whose prices a stamp changes.
	constructor(onchange) {
		this.onchange = onchange;
	}

	async load() {
		try {
			this.stamps = await get('/special-stamps');
		} catch {
			// The box stays as it was; the items still load.
		}
		// Open the box the first time there's something in it, where there's room.
		if (!this.#touched) {
			this.open = this.inBox.length > 0 && innerWidth >= BOX_CLEAR_WIDTH;
			this.#touched = true;
		}
	}

	// The item that can take a stamp under a screen point, by id, or null.
	#itemAt(x, y) {
		const el = document.elementFromPoint(x, y)?.closest('[data-coupon-item]');
		return el ? Number(el.dataset.couponItem) : null;
	}

	// Dragging a stamp out of the box: a copy follows the pointer, and letting
	// go over an item sticks it on. A press without a drag is a click, which
	// StampBox turns into pick.
	startDrag = (stamp, e) => {
		if (e.button !== 0) return;
		const el = e.currentTarget;
		el.setPointerCapture(e.pointerId);
		this.drag = { stamp, cx: e.clientX, cy: e.clientY, sx: e.clientX, sy: e.clientY, moved: false, over: null };
		const move = (ev) => {
			this.drag.cx = ev.clientX;
			this.drag.cy = ev.clientY;
			if (Math.hypot(ev.clientX - this.drag.sx, ev.clientY - this.drag.sy) > 6) this.drag.moved = true;
			this.drag.over = this.#itemAt(ev.clientX, ev.clientY);
		};
		const up = (ev) => {
			el.removeEventListener('pointermove', move);
			el.removeEventListener('pointerup', up);
			el.removeEventListener('pointercancel', up);
			const d = this.drag;
			this.drag = null;
			if (!d?.moved) return;
			el.dataset.dragged = '1';
			const at = ev.type === 'pointerup' ? this.#itemAt(ev.clientX, ev.clientY) : null;
			if (at) this.stick(d.stamp, at);
		};
		el.addEventListener('pointermove', move);
		el.addEventListener('pointerup', up);
		el.addEventListener('pointercancel', up);
	};

	// Clicking (or Enter on) a stamp in the box: the items it can go on offer
	// to take it. Again puts it back.
	pick = (stamp) => {
		this.error = '';
		this.picking = this.picking?.id === stamp.id ? null : stamp;
	};

	async stick(stamp, itemId) {
		this.picking = null;
		await this.#change(() => api('POST', `/special-stamps/${stamp.id}/shop-item`, { shop_item_id: itemId, rotation: Math.round(Math.random() * 20 - 10) }));
	}

	async peel(stampId) {
		await this.#change(() => api('DELETE', `/special-stamps/${stampId}/shop-item`));
	}

	async #change(request) {
		this.error = '';
		this.busy = true;
		try {
			const changed = await request();
			this.stamps = this.stamps.map((s) => (s.id === changed.id ? changed : s));
			rail.stampsVersion++;
			await this.onchange?.();
		} catch (e) {
			this.error = e.message;
		} finally {
			this.busy = false;
		}
	}
}
