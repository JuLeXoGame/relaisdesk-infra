'use strict';
(() => {
  let current = null, generation = 0;
  const termsHash = '84c094862f7f673468bf67f06b4a8707995efa4897ec41ffba3d480a372cf21a';
  const termsVersion = '2026-12-11-prestations-v3';
  const stateLabels = { prepared: 'Préparée', open: 'En cours', finished: 'Clôturée', cancelled: 'Annulée' };
  const held = work => work.mode === 'hourly' && work.pay_timing === 'start';
  const rateTerms = rate => rate.mode === 'hourly'
    ? (rate.pay_timing === 'end' ? '/ heure connectée — paiement à la fin' : '/ heure connectée — empreinte bancaire au début')
    : (rate.pay_timing === 'end' ? '— forfait payé à la fin' : '— forfait payé au début');
  function paymentLabel(work) {
    if (work.paid) return 'Payé';
    if (held(work)) {
      if (work.authorized) return `Garanti : ${money(work.hold_cents / 100)} bloqués sur la carte`;
      if (work.state === 'cancelled') return 'Empreinte libérée';
      if (work.state === 'finished') return 'Empreinte libérée, rien à débiter';
      return `Empreinte de ${money(work.hold_cents / 100)} en attente`;
    }
    return work.pay_timing === 'end' && work.state !== 'finished' ? 'Paiement à la fin' : 'Non payé';
  }
  const node = (tag, value) => { const n = document.createElement(tag); n.textContent = value; return n; };
  const request = async (suffix = '', method = 'GET', body) => (await api(`/api/v1/customer/service-billing${suffix}`, { method, ...(body !== undefined ? { body: JSON.stringify(body) } : {}) })).json();
  const report = error => setMessage(byId('serviceStatus'), error.message, true);
  function navigation() { byId('servicesNav').hidden = state.data?.customer_role !== 'owner' || !state.data?.licenses?.length; }
  async function load() {
    const version = ++generation, token = state.token;
    try {
      const next = await request();
      if (version !== generation || !token || state.token !== token) return;
      current = next;
      const accepted = next.terms?.accepted_at > 0;
      const configurable = next.available && next.active_license && accepted;
      byId('serviceTermsForm').hidden = accepted;
      byId('serviceTermsAccept').checked = false;
      byId('serviceTermsForm').querySelector('button').disabled = true;
      byId('serviceTermsStatus').textContent = accepted ? `Conditions ${next.terms.version} acceptées le ${new Date(next.terms.accepted_at * 1000).toLocaleString('fr-FR')}.` : 'Acceptez les conditions de cette option avant de configurer Stripe ou de l’activer.';
      setMessage(byId('serviceStatus'), !next.available ? 'Option non activée sur le serveur. Le catalogue est consultable ; aucun nouvel encaissement ne peut être lancé.' : next.merchant.enabled ? 'Prestations activées pour votre entreprise.' : 'Prestations désactivées. Terminez la configuration Stripe avant activation.');
      byId('serviceToggle').textContent = next.merchant.enabled ? 'Désactiver les nouvelles prestations' : 'Activer les prestations';
      byId('serviceToggle').disabled = !next.merchant.enabled && !configurable;
      byId('serviceConnect').disabled = !configurable;
      byId('serviceConnect').textContent = next.merchant.account_id ? 'Reprendre ou modifier la configuration Stripe' : 'Configurer mon compte Stripe';
      byId('serviceStepTerms').classList.toggle('done', accepted);
      byId('serviceStepStripe').classList.toggle('done', !!next.merchant.enabled);
      byId('serviceStepEnable').classList.toggle('done', !!next.merchant.enabled);
      byId('serviceRateForm').querySelector('button').disabled = !configurable;
      byId('serviceRates').replaceChildren();
      for (const rate of next.rates) {
        const row = node('article', ''); row.className = 'license-card';
        row.append(node('h3', rate.label), node('p', `${money(rate.cents / 100)} ${rateTerms(rate)}${rate.active ? '' : ' (archivé)'}`));
        if (rate.active && next.available) {
          const archive = node('button', 'Archiver'); archive.type = 'button'; archive.className = 'button secondary';
          archive.addEventListener('click', async () => { archive.disabled = true; try { await request(`/rates/${encodeURIComponent(rate.id)}`, 'DELETE'); await load(); } catch (e) { report(e); archive.disabled = false; } });
          row.append(archive);
        }
        byId('serviceRates').append(row);
      }
      byId('serviceWork').replaceChildren();
      for (const work of next.work) {
        const row = node('article', ''); row.className = 'license-card';
        row.append(node('h3', work.label), node('p', `${work.id} — ${work.target_id}`), node('p', `${(work.connected_ms / 60000).toFixed(2)} min confirmées${held(work) ? ` sur ${Math.round(work.cap_ms / 60000)} min maximum` : ''} — ${money(work.amount_cents / 100)} — ${stateLabels[work.state] || work.state} — ${paymentLabel(work)}`));
        const action = (label, suffix) => {
          const button = node('button', label); button.type = 'button'; button.className = 'button secondary';
          button.addEventListener('click', async () => {
            if (suffix === 'finish' && !confirm('Toutes les prises en main de cette prestation sont-elles fermées ? Le montant sera figé.')) return;
            button.disabled = true;
            try { await request(`/work/${encodeURIComponent(work.id)}/${suffix}`, 'POST', {}); await load(); } catch (e) { report(e); button.disabled = false; }
          }); row.append(button);
        };
        const live = work.state === 'open' || work.state === 'prepared';
        const startedOK = held(work) ? work.authorized : (work.pay_timing === 'end' || work.paid);
        if (live && startedOK) action('Clôturer après déconnexion', 'finish');
        if (live && !work.paid && (held(work) || !work.checkout_url)) action(held(work) && (work.authorized || work.checkout_url) ? 'Annuler et libérer l’empreinte' : 'Annuler la prestation', 'cancel');
        if (!work.paid && next.available) {
          if (work.pay_timing === 'start' && work.state === 'prepared' && !(held(work) && work.authorized)) action(held(work) ? 'Préparer le lien d’empreinte bancaire' : 'Préparer le lien de paiement', 'checkout');
          if (work.pay_timing !== 'start' && work.state === 'finished') action('Préparer le lien de paiement', 'checkout');
          if (held(work) && work.state === 'finished' && work.authorized) action('Débiter le montant', 'checkout');
        }
        if (work.checkout_url && !work.paid && !(held(work) && (work.authorized || work.state !== 'prepared'))) {
          const u = new URL(work.checkout_url);
          if (u.protocol === 'https:' && u.host === 'checkout.stripe.com' && !u.username && !u.password) {
            const copy = node('button', 'Copier le lien pour le client'); copy.type = 'button'; copy.className = 'button secondary';
            copy.addEventListener('click', () => copyTextToClipboard(u.href, 'Lien copié. Le client doit payer sans partage d’écran actif, ou sur son téléphone.')); row.append(copy);
          }
        }
        byId('serviceWork').append(row);
      }
      if (!next.work.length) byId('serviceWork').append(node('p', 'Aucune prestation. Sélectionnez « Connexion & Prestation » dans l’application technicien.'));
    } catch (e) { if (version === generation && state.token === token) report(e); }
  }
  byId('serviceRefresh').addEventListener('click', load);
  // Le bouton reste grisé tant que la case n'est pas cochée : sans cela, le
  // navigateur refusait l'envoi avec une simple bulle, facile à manquer.
  byId('serviceTermsAccept').addEventListener('change', event => {
    byId('serviceTermsForm').querySelector('button').disabled = !event.currentTarget.checked;
  });
  byId('serviceTermsForm').addEventListener('submit', async event => {
    event.preventDefault();
    if (!byId('serviceTermsAccept').checked) { setMessage(byId('serviceStatus'), 'Cochez d’abord la case d’acceptation des conditions.', true); return; }
    if (!current?.terms) { setMessage(byId('serviceStatus'), 'Conditions non chargées : cliquez sur « Actualiser ».', true); return; }
    const button = event.currentTarget.querySelector('button'); button.disabled = true;
    try {
      if (current.terms.version !== termsVersion || current.terms.sha256 !== termsHash) throw new Error('Actualisez le portail pour lire les nouvelles conditions avant acceptation.');
      await request('/terms/accept', 'POST', { accepted: true, version: current.terms.version, sha256: current.terms.sha256 });
      await load();
    } catch (e) { report(e); } finally { button.disabled = !byId('serviceTermsAccept').checked; }
  });
  byId('serviceConnect').addEventListener('click', async event => {
    const button = event.currentTarget, token = state.token; button.disabled = true;
    try {
      const result = await request('/onboarding', 'POST', {});
      if (!token || token !== state.token) return;
      const u = new URL(result.url);
      if (u.protocol !== 'https:' || u.host !== 'connect.stripe.com' || u.username || u.password) throw new Error('Lien Stripe refusé.');
      location.assign(u.href);
    } catch (e) { report(e); } finally { button.disabled = false; }
  });
  byId('serviceToggle').addEventListener('click', async event => {
    if (!current) return;
    const button = event.currentTarget; button.disabled = true;
    try { await request('', 'PUT', { enabled: !current.merchant.enabled }); await load(); } catch (e) { report(e); } finally { button.disabled = !current?.merchant.enabled && !(current?.available && current?.active_license && current?.terms?.accepted_at); }
  });
  byId('serviceRateForm').addEventListener('submit', async event => {
    event.preventDefault(); const button = event.currentTarget.querySelector('button'); button.disabled = true;
    try {
      const value = byId('serviceRateAmount').value.trim().replace(',', '.');
      if (!/^\d{1,5}(\.\d{1,2})?$/.test(value)) throw new Error('Montant invalide.');
      const [whole, decimal = ''] = value.split('.'); const cents = Number(whole) * 100 + Number(decimal.padEnd(2, '0'));
      await request('/rates', 'POST', { label: byId('serviceRateLabel').value.trim(), mode: byId('serviceRateMode').value, pay_timing: byId('serviceRatePayTiming').value, cents });
      byId('serviceRateForm').reset(); await load();
    } catch (e) { report(e); } finally { button.disabled = !current?.available; }
  });
  window.rdServices = { load, navigation, clear() { generation++; current = null; byId('serviceRates').replaceChildren(); byId('serviceWork').replaceChildren(); byId('serviceStatus').textContent = ''; byId('serviceTermsStatus').textContent = ''; byId('serviceTermsForm').reset(); byId('serviceTermsForm').hidden = true; byId('serviceRateForm').reset(); byId('servicesNav').hidden = true; for (const id of ['serviceStepTerms', 'serviceStepStripe', 'serviceStepEnable']) byId(id).classList.remove('done'); } };
})();
