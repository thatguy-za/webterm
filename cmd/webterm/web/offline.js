'use strict';

/* A copy of your own saved credentials kept on this device, for when the server can't be reached. It is read
   only: a web app can't open SSH connections itself. Encrypted here with a passphrase that is never stored. */

const OFFLINE_KEY = 'wt_offline';
const OFFLINE_DAYS = 30;
const OFFLINE_ITERATIONS = 600000;
const OFFLINE_MIN_PASSPHRASE = 12;
const OFFLINE_LOCK_MS = 5 * 60 * 1000;

// Browsers only offer encryption over HTTPS or on localhost.
const canKeepOfflineCopy = () => window.isSecureContext && !!(window.crypto && crypto.subtle);

function readOfflineCopy() {
  try {
    const c = JSON.parse(localStorage.getItem(OFFLINE_KEY));
    if (!c) return null;
    if (Date.now() < c.expires) return c;
    dropOfflineCopy();
  } catch (e) { /* no storage, or nothing readable */ }
  return null;
}

function dropOfflineCopy() {
  try { localStorage.removeItem(OFFLINE_KEY); } catch (e) { /* no storage */ }
}

const toB64 = buf => { let s = ''; new Uint8Array(buf).forEach(b => { s += String.fromCharCode(b); }); return btoa(s); };
const fromB64 = s => Uint8Array.from(atob(s), c => c.charCodeAt(0));

async function offlineKey(passphrase, salt) {
  const base = await crypto.subtle.importKey('raw', new TextEncoder().encode(passphrase), 'PBKDF2', false, ['deriveKey']);
  return crypto.subtle.deriveKey({ name: 'PBKDF2', hash: 'SHA-256', salt, iterations: OFFLINE_ITERATIONS },
    base, { name: 'AES-GCM', length: 256 }, false, ['encrypt', 'decrypt']);
}

// user and expires are readable without the passphrase, and bound to the data so they can't be edited.
const offlineAAD = c => new TextEncoder().encode(JSON.stringify([c.user, c.saved, c.expires]));

async function writeOfflineCopy(user, data, passphrase) {
  const salt = crypto.getRandomValues(new Uint8Array(16)), iv = crypto.getRandomValues(new Uint8Array(12));
  const saved = Date.now();
  const c = { user, saved, expires: saved + OFFLINE_DAYS * 86400000, salt: toB64(salt), iv: toB64(iv) };
  c.data = toB64(await crypto.subtle.encrypt({ name: 'AES-GCM', iv, additionalData: offlineAAD(c) },
    await offlineKey(passphrase, salt), new TextEncoder().encode(JSON.stringify(data))));
  localStorage.setItem(OFFLINE_KEY, JSON.stringify(c));
}

async function openOfflineCopy(c, passphrase) {
  try {
    const plain = await crypto.subtle.decrypt({ name: 'AES-GCM', iv: fromB64(c.iv), additionalData: offlineAAD(c) },
      await offlineKey(passphrase, fromB64(c.salt)), fromB64(c.data));
    return JSON.parse(new TextDecoder().decode(plain));
  } catch (e) {
    throw new Error('Wrong passphrase.');
  }
}

const offlineDate = ms => new Date(ms).toLocaleDateString(undefined, { day: 'numeric', month: 'short', year: 'numeric' });

function unlockOfflineCopy() {
  const c = readOfflineCopy();
  if (!c) return toast('There is no offline copy on this device', 'err');
  dialog('Open offline copy', '<label>Offline passphrase<input type="password" name="passphrase" required autocomplete="off" ' + NO_FILL + '></label>', {
    description: `Saved for ${esc(c.user)} on ${offlineDate(c.saved)}.`, submitLabel: 'Unlock',
    onSubmit: async fd => showOfflineCopy(c, await openOfflineCopy(c, fd.get('passphrase'))),
  });
}

// Hands the host to whichever SSH app on the device opens ssh:// links. The password is never put in the link.
function offlineSSHURL(h) {
  const address = h.address.includes(':') ? `[${h.address}]` : encodeURIComponent(h.address);
  return `ssh://${h.username ? encodeURIComponent(h.username) + '@' : ''}${address}:${h.port}`;
}

function showOfflineCopy(c, data) {
  const copies = []; // what each button copies, by index, so secrets are never written into the page
  const copyButton = (label, name, value) => button(label, { attrs: `data-copy="${copies.push(value) - 1}" aria-label="${esc(`${label} for ${name}`)}"` });
  const hosts = data.hosts.map(h => itemRow({
    title: esc(h.name),
    tags: tag(h.protocol.toUpperCase()),
    meta: `<div class="muted small">${esc(h.username ? h.username + '@' : '')}${esc(h.address)}:${h.port}${h.key ? ` · key ${esc(h.key)}` : ''}</div>`,
    actions: (h.protocol === 'ssh' ? button('Open in SSH app', { attrs: `data-ssh="${esc(offlineSSHURL(h))}" aria-label="${esc(`Open in SSH app for ${h.name}`)}"` }) : '') +
      copyButton('Copy address', h.name, h.address) + (h.password ? copyButton('Copy password', h.name, h.password) : ''),
  })).join('');
  const keys = data.keys.map(k => itemRow({ title: esc(k.name), actions: copyButton('Copy private key', k.name, k.private_key) })).join('');
  const d = dialog('Offline copy', `<div class="offline-list stack">
    ${hosts ? panel(hosts) : '<p class="muted">No hosts were saved.</p>'}
    ${keys ? sectionHead('SSH keys') + panel(keys) : ''}</div>`,
  { wide: true, description: `Saved ${offlineDate(c.saved)}. Removed from this device after ${offlineDate(c.expires)}.` });
  d.querySelectorAll('[data-ssh]').forEach(b => b.addEventListener('click', () => window.location.assign(b.dataset.ssh)));
  d.querySelectorAll('[data-copy]').forEach(b => b.addEventListener('click', () => copyText(copies[Number(b.dataset.copy)])));
  // Locks itself, so an unlocked list isn't left on screen.
  const timer = setTimeout(() => d.close(), OFFLINE_LOCK_MS);
  d.addEventListener('close', () => { clearTimeout(timer); copies.length = 0; });
}

/* ---------- Settings, Security ---------- */

function offlineCopyPanel() {
  if (!state.offline_copy) return '';
  if (!canKeepOfflineCopy()) {
    return panel(settingRow('Offline copy on this device', 'Needs WebTerm to be opened over HTTPS.', ''));
  }
  const c = readOfflineCopy();
  const mine = c && c.user === state.user.username;
  return `<div class="offline-setting">${panel(settingRow('Offline copy on this device',
    mine ? `Saved ${offlineDate(c.saved)}, until ${offlineDate(c.expires)}. It does not update itself.`
      : 'Keeps your saved passwords and keys here, encrypted, to look up when the server can’t be reached.',
    mine ? button('Open', { attrs: 'id="off-open"' }) + button('Update', { attrs: 'id="off-save"' }) + button('Delete', { kind: 'danger', attrs: 'id="off-drop"' })
      : button('Save a copy', { attrs: 'id="off-save"' })))}</div>`;
}

function bindOfflineCopyPanel(body) {
  const on = (sel, fn) => { const b = body.querySelector(sel); if (b) b.addEventListener('click', fn); };
  on('#off-open', unlockOfflineCopy);
  on('#off-drop', () => { dropOfflineCopy(); toast('Offline copy deleted'); renderSettingsBody(); });
  on('#off-save', () => dialog('Save an offline copy', `
    <label>Your password<input type="password" name="password" required autocomplete="current-password"></label>
    <label>Offline passphrase<input type="password" name="passphrase" required autocomplete="off" ${NO_FILL}></label>
    <label>Confirm passphrase<input type="password" name="confirm" required autocomplete="off" ${NO_FILL}></label>`, {
    description: `Use a new, long passphrase: at least ${OFFLINE_MIN_PASSPHRASE} characters. Anyone who gets this device’s data can keep guessing it, and two-factor doesn’t protect the copy.`,
    submitLabel: 'Save copy',
    onSubmit: async fd => {
      const phrase = fd.get('passphrase');
      if (phrase.length < OFFLINE_MIN_PASSPHRASE) throw new Error(`Use at least ${OFFLINE_MIN_PASSPHRASE} characters.`);
      if (phrase !== fd.get('confirm')) throw new Error('Passphrases do not match.');
      const data = await api('POST', '/offline-copy', { password: fd.get('password') });
      await writeOfflineCopy(state.user.username, data, phrase);
      toast('Offline copy saved');
      renderSettingsBody();
    },
  }));
}
