<script>
	import { onMount } from 'svelte';
	import { api, get } from '../api.js';
	import { session, refresh } from '../session.svelte.js';
	import { date } from '../format.js';

	let q = $state('');
	let users = $state([]);
	let boxTypes = $state([]);
	let stampTypes = $state([]);
	let selected = $state(null);
	let msg = $state(null);
	let adjust = $state({ amount: 0, note: '' });
	let boxTypeId = $state('');
	let stampTypeId = $state('');
	// Role changes are drafted here and only saved with the Save button.
	let roleDraft = $state({}); // user id → role
	// Roles for people who haven't signed in yet, by email.
	let invites = $state([]);
	let invite = $state({ email: '', as: 'software' }); // as: a key of BY_EMAIL

	async function search(e) {
		e?.preventDefault();
		try {
			users = await get('/admin/users' + (q ? `?q=${encodeURIComponent(q)}` : ''));
		} catch (err) {
			msg = { tone: 'warn', text: err.message };
		}
	}
	const loadInvites = async () => (invites = await get('/admin/role-invites'));
	onMount(async () => {
		search();
		loadInvites();
		[boxTypes, stampTypes] = await Promise.all([get('/admin/box-types'), get('/admin/special-stamp-types')]);
	});

	async function run(fn, ok) {
		msg = null;
		try {
			const res = await fn();
			msg = { tone: 'good', text: ok(res) };
			await search();
			if (selected) selected = users.find((u) => u.id === selected.id) ?? selected;
			if (selected?.id === session.me.id) refresh();
		} catch (err) {
			msg = { tone: 'warn', text: err.message };
		}
	}

	function setRole(u) {
		const role = roleDraft[u.id];
		const self = u.id === session.me.id;
		const warning = self && role !== 'admin' ? '\n\nThis is you: you will lose access to Admin.' : '';
		if (!confirm(`Change ${u.name} from ${u.role} to ${role}?${warning}`)) return;
		run(() => api('PATCH', `/admin/users/${u.id}`, { role }), (r) => `${r.name} is now ${r.role}.`).then(() => delete roleDraft[u.id]);
	}
	// Which review stages a reviewer can decide. Admins can decide all of them.
	const PERMS = [
		['can_review', 'Software review'],
		['can_hardware_review', 'Hardware review'],
		['can_fraud_review', 'Fraud check'],
		['can_hardware_fraud_review', 'Hardware fraud check'],
		['can_hq_review', 'HQ sign-off']
	];
	function setPerm(u, key, value) {
		const label = PERMS.find(([k]) => k === key)[1];
		run(() => api('PATCH', `/admin/users/${u.id}`, { [key]: value }), (r) => `${r.name} ${value ? 'can now do' : 'can no longer do'} ${label.toLowerCase()}.`);
	}
	// The Smugglers' Emporium: reviewers and admins are in anyway; anyone
	// else an admin lets in, saying why.
	let emporiumNote = $state('');
	function letIn(u) {
		run(() => api('PATCH', `/admin/users/${u.id}`, { emporium_access: true, emporium_note: emporiumNote }), (r) => `${r.name} is in the Smugglers' Emporium.`).then(() => (emporiumNote = ''));
	}
	function letOut(u) {
		if (!confirm(`Take ${u.name} out of the Smugglers' Emporium?`)) return;
		run(() => api('PATCH', `/admin/users/${u.id}`, { emporium_access: false }), (r) => `${r.name} is out of the Smugglers' Emporium.`);
	}
	const doAdjust = (e) => {
		e.preventDefault();
		run(() => api('POST', `/admin/users/${selected.id}/stamp-adjustments`, { amount: Number(adjust.amount), note: adjust.note }), (r) => `${r.name} now has ${r.stamps} tickets.`).then(() => (adjust = { amount: 0, note: '' }));
	};
	const giveBox = () => run(() => api('POST', `/admin/users/${selected.id}/boxes`, { box_type_id: Number(boxTypeId) }), () => `Gave ${selected.name} a box.`);
	const giveStamp = () => run(() => api('POST', `/admin/users/${selected.id}/special-stamps`, { special_stamp_type_id: Number(stampTypeId) }), (s) => `Gave ${selected.name} a ${s.type.name}. It opens on their Home next time they're there.`);

	// A role by Hack Club Auth email: changes now if they've signed in, or
	// waits for their first sign-in (PUT /admin/roles-by-email).
	// A reviewer gets exactly the first reviews picked here.
	const BY_EMAIL = {
		participant: { label: 'User', sets: { role: 'participant' } },
		software: { label: 'Software reviewer', sets: { role: 'reviewer', can_review: true } },
		hardware: { label: 'Hardware reviewer', sets: { role: 'reviewer', can_hardware_review: true } },
		both: { label: 'Software + hardware reviewer', sets: { role: 'reviewer', can_review: true, can_hardware_review: true } },
		admin: { label: 'Admin', sets: { role: 'admin' } }
	};
	// What a person or an invite is, in words.
	function roleName(u) {
		if (u.role !== 'reviewer') return u.role === 'participant' ? 'user' : u.role;
		return [u.can_review && 'software', u.can_hardware_review && 'hardware'].filter(Boolean).join(' + ') + ' reviewer';
	}
	async function setByEmail(e) {
		e.preventDefault();
		msg = null;
		const { email } = invite;
		const { sets } = BY_EMAIL[invite.as];
		const self = email.trim().toLowerCase() === session.me.email.toLowerCase();
		if (self && sets.role !== 'admin' && !confirm('This is you: you will lose access to Admin. Continue?')) return;
		try {
			const r = await api('PUT', '/admin/roles-by-email', { email, ...sets });
			msg = {
				tone: 'good',
				text:
					r.applied === 'now'
						? `${r.user.name}'s role is now ${roleName(r.user)}.${r.user.role === 'reviewer' && !r.user.can_fraud_review && !r.user.can_hardware_fraud_review && !r.user.can_hq_review ? ' They can do first reviews; tick other stages in the table.' : ''}`
						: r.applied === 'on_sign_in'
							? `${r.invite.email} gets the ${roleName(r.invite)} role when they first sign in.`
							: `${email.trim()} hasn't signed in yet, and no role is waiting for them now.`
			};
			invite = { email: '', as: invite.as };
			await Promise.all([loadInvites(), search()]);
		} catch (err) {
			msg = { tone: 'warn', text: err.message };
		}
	}
	async function removeInvite(i) {
		if (!confirm(`Remove the ${roleName(i)} invite for ${i.email}?`)) return;
		msg = null;
		try {
			await api('DELETE', `/admin/role-invites/${i.id}`);
			msg = { tone: 'good', text: `Removed the invite for ${i.email}.` };
		} catch (err) {
			msg = { tone: 'warn', text: err.message };
		}
		await loadInvites();
	}
</script>

<div class="stack">
	<section class="card">
		<div><h2>Set a role by email</h2><p class="small muted">Their Hack Club Auth email. If they've signed in, it changes now; if not, they get it the first time they sign in.</p></div>
		<form class="row" onsubmit={setByEmail}>
			<input type="email" bind:value={invite.email} placeholder="orpheus@hackclub.com" required aria-label="Email" style="max-width: 320px" />
			<select bind:value={invite.as} aria-label="Role" style="max-width: 260px">
				{#each Object.entries(BY_EMAIL) as [key, r]}<option value={key}>{r.label}</option>{/each}
			</select>
			<button class="btn primary">Set role</button>
		</form>
	</section>

	<form class="row" onsubmit={search}>
		<input type="search" bind:value={q} placeholder="Name, email or Slack ID" aria-label="Search people" style="max-width: 320px" />
		<button class="btn">Search</button>
		<span class="small muted">Without a search: the newest 50.</span>
	</form>
	<div role="status" aria-live="polite">{#if msg}<p class="callout {msg.tone} small">{msg.text}</p>{/if}</div>

	<div class="card table-wrap">
		<table>
			<thead><tr><th>Name</th><th>Email</th><th>Slack</th><th>Tickets</th><th>Verified</th><th>Role</th><th>Review stages</th><th></th></tr></thead>
			<tbody>
				{#each users as u}
					<tr class:you={selected?.id === u.id}>
						<td>{u.name}{#if u.emporium_access_at} <span class="badge warn tiny-badge" title="In the Smugglers' Emporium{u.emporium_note ? `: ${u.emporium_note}` : ''}">Emporium</span>{/if}</td>
						<td class="small">{u.email}</td>
						<td class="small">{u.slack_id ?? '–'}</td>
						<td>{u.stamps}</td>
						<td class="small">{u.verification_status}{u.ysws_eligible ? ' ✓' : ''}</td>
						<td>
							{#if u.role === 'superadmin'}
								<span title="Superadmins are set in the code (backend/main.go)">superadmin</span>
							{:else}
								<div class="row" style="flex-wrap: nowrap; gap: 6px">
									<select value={roleDraft[u.id] ?? u.role} onchange={(e) => (roleDraft[u.id] = e.currentTarget.value)} aria-label="Role for {u.name}" style="padding: 3px 6px">
										<option>participant</option><option>reviewer</option><option>admin</option>
									</select>
									{#if roleDraft[u.id] && roleDraft[u.id] !== u.role}
										<button class="btn small primary" onclick={() => setRole(u)}>Save</button>
										<button class="btn small ghost" onclick={() => delete roleDraft[u.id]}>Undo</button>
									{/if}
								</div>
							{/if}
						</td>
						<td class="small">
							{#if u.role === 'admin' || u.role === 'superadmin'}
								<span class="muted">All (admin)</span>
							{:else if u.role === 'reviewer'}
								<div class="stack-sm">
									{#each PERMS as [key, label]}
										<label class="check"><input type="checkbox" checked={u[key]} onchange={(e) => setPerm(u, key, e.currentTarget.checked)} /> {label}</label>
									{/each}
								</div>
							{:else}
								<span class="muted">–</span>
							{/if}
						</td>
						<td><button class="btn small ghost" onclick={() => (selected = u)}>Manage</button></td>
					</tr>
				{/each}
			</tbody>
		</table>
	</div>

	{#if selected}
		<section class="card">
			<div class="card-title"><h2>{selected.name}: {selected.stamps} tickets</h2><button class="link-btn small" onclick={() => (selected = null)}>Close</button></div>
			<form class="row" onsubmit={doAdjust}>
				<input type="number" bind:value={adjust.amount} style="max-width: 110px" aria-label="Amount" />
				<input bind:value={adjust.note} placeholder="Why (required)" required style="max-width: 320px" />
				<button class="btn">Adjust tickets</button>
				<span class="small muted">Negative takes tickets away, even below zero.</span>
			</form>
			<div class="row">
				<select bind:value={boxTypeId} style="max-width: 220px" aria-label="Box type">
					<option value="" disabled>Box type…</option>
					{#each boxTypes as b}<option value={b.id}>{b.name}</option>{/each}
				</select>
				<button class="btn" disabled={!boxTypeId} onclick={giveBox}>Give box</button>
				<select bind:value={stampTypeId} style="max-width: 220px" aria-label="Special stamp type">
					<option value="" disabled>Special stamp…</option>
					{#each stampTypes as t}<option value={t.id}>{t.name}</option>{/each}
				</select>
				<button class="btn" disabled={!stampTypeId} onclick={giveStamp}>Give stamp</button>
			</div>
			<div class="stack-sm">
				<h3>Smugglers' Emporium</h3>
				{#if selected.role !== 'participant'}
					<p class="small muted">In, as {selected.role === 'reviewer' ? 'a reviewer' : `an ${selected.role}`}.</p>
				{:else if selected.emporium_access_at}
					<p class="small">In since {date(selected.emporium_access_at)}{selected.emporium_note ? `: ${selected.emporium_note}` : ''}.</p>
					<div class="row"><button class="btn small ghost" onclick={() => letOut(selected)}>Take them out</button></div>
				{:else}
					<form class="row" onsubmit={(e) => { e.preventDefault(); letIn(selected); }}>
						<input bind:value={emporiumNote} placeholder="Why: the project that earned it" maxlength="300" style="max-width: 360px" aria-label="Why they're let in" />
						<button class="btn">Let them in</button>
					</form>
				{/if}
			</div>
		</section>
	{/if}

	{#if invites.length}
		<section class="card">
			<div><h2>Waiting for sign-in</h2><p class="small muted">Roles set by email for people who haven't signed in yet. They get them the first time they do.</p></div>
				<div class="table-wrap">
					<table>
						<thead><tr><th>Email</th><th>Role</th><th>Added by</th><th></th></tr></thead>
						<tbody>
							{#each invites as i}
								<tr>
									<td class="small">{i.email}</td>
									<td>{roleName(i)}</td>
									<td class="small">{i.invited_by_name ?? '–'}, {date(i.created_at)}</td>
									<td><button class="btn small ghost" onclick={() => removeInvite(i)}>Remove</button></td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>

		</section>
	{/if}
</div>
