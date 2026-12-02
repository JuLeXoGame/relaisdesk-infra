(function() {
  const params = new URLSearchParams(window.location.search);
  const port = params.get('port');
  const state = params.get('state');
  const proto = params.get('proto');

  // Scrub OAuth loopback parameters from the address bar immediately.
  if (window.location.search && window.history && window.history.replaceState) {
    try {
      window.history.replaceState(null, '', window.location.pathname);
    } catch (_) {}
  }

  const messageBox = document.getElementById('authMessage');
  const googleSection = document.getElementById('googleSection');
  const redirectHelp = document.getElementById('redirectHelp');
  const fallbackLink = document.getElementById('fallbackRedirectLink');

  function showMessage(text, isError) {
    if (!messageBox) return;
    messageBox.textContent = text;
    messageBox.style.display = 'block';
    if (isError) {
      messageBox.className = 'banner error';
      messageBox.style.background = 'rgba(239, 68, 68, 0.15)';
      messageBox.style.borderColor = 'rgba(239, 68, 68, 0.4)';
      messageBox.style.color = '#fca5a5';
    } else {
      messageBox.className = 'banner success';
      messageBox.style.background = 'rgba(34, 197, 94, 0.15)';
      messageBox.style.borderColor = 'rgba(34, 197, 94, 0.4)';
      messageBox.style.color = '#86efac';
    }
  }

  // Validate query parameters strictly (state must be hex/alphanumeric >= 16 chars)
  const portNum = parseInt(port, 10);
  if (!port || !/^\d+$/.test(port) || isNaN(portNum) || portNum < 1024 || portNum > 65535 || !state || !/^[A-Za-z0-9_-]{16,128}$/.test(state)) {
    showMessage('Paramètres de connexion invalides ou expirés. Veuillez relancer la connexion depuis votre application RelaisDesk Technicien.', true);
    if (googleSection) googleSection.style.display = 'none';
    return;
  }

  function submitPostForm(callbackBase, credential) {
    const form = document.createElement('form');
    form.method = 'POST';
    form.action = callbackBase;
    form.style.display = 'none';
    const credInput = document.createElement('input');
    credInput.type = 'hidden';
    credInput.name = 'credential';
    credInput.value = credential;
    const stateInput = document.createElement('input');
    stateInput.type = 'hidden';
    stateInput.name = 'state';
    stateInput.value = state;
    form.appendChild(credInput);
    form.appendChild(stateInput);
    document.body.appendChild(form);
    form.submit();
  }

  async function handleDesktopGoogleLogin(response) {
    if (!response || !response.credential) {
      showMessage('Impossible de récupérer les informations de connexion Google.', true);
      return;
    }

    showMessage('✓ Connexion Google confirmée. Transmission sécurisée vers RelaisDesk Technicien…', false);
    if (googleSection) googleSection.style.display = 'none';

    const callbackBase = 'http://127.0.0.1:' + portNum + '/callback';

    // Prefer POST body over query string so the Google ID token never enters
    // browser history, Referer headers, or local navigation logs.
    try {
      const resp = await fetch(callbackBase, {
        method: 'POST',
        headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
        body: new URLSearchParams({ credential: response.credential, state })
      });
      if (resp.ok) {
        showMessage('✓ Connexion transmise à RelaisDesk Technicien ! Vous pouvez fermer cet onglet.', false);
        if (redirectHelp) redirectHelp.style.display = 'none';
        setTimeout(() => { try { window.close(); } catch (_) {} }, 2500);
        return;
      }
    } catch (_) {
      // Fall through: either Private Network Access blocked fetch() or a legacy v1.0.0 client is listening.
    }

    if (proto === 'post') {
      // Modern desktop client: never put the credential in a URL; fall back to a POST form submission.
      if (fallbackLink) {
        fallbackLink.href = '#';
        fallbackLink.addEventListener('click', (e) => {
          e.preventDefault();
          submitPostForm(callbackBase, response.credential);
        });
      }
      if (redirectHelp) redirectHelp.style.display = 'block';
      submitPostForm(callbackBase, response.credential);
      return;
    }

    // Backward-compatible fallback for already-installed v1.0.0 desktop launchers
    // that have not yet been updated to POST callback support.
    const legacyCallbackUrl = callbackBase + '?credential=' + encodeURIComponent(response.credential) + '&state=' + encodeURIComponent(state);
    if (fallbackLink) {
      fallbackLink.href = legacyCallbackUrl;
    }
    if (redirectHelp) {
      redirectHelp.style.display = 'block';
    }
    window.location.href = legacyCallbackUrl;
  }

  function initGoogleSignIn() {
    const container = document.getElementById('googleSignInBtn');
    if (!container) return;

    if (typeof google === 'undefined' || !google.accounts || !google.accounts.id) {
      setTimeout(initGoogleSignIn, 150);
      return;
    }

    try {
      google.accounts.id.initialize({
        client_id: '226991768980-c2rcfkicoft0hl9m346n45ad088utri9.apps.googleusercontent.com',
        callback: handleDesktopGoogleLogin,
        auto_select: false
      });

      google.accounts.id.renderButton(container, {
        type: 'standard',
        theme: 'filled_blue',
        size: 'large',
        text: 'signin_with',
        shape: 'rectangular',
        logo_alignment: 'left',
        width: 300
      });
    } catch (err) {
      console.error('Erreur initialisation Google Sign-In:', err);
      showMessage('Erreur lors du chargement du module Google Sign-In.', true);
    }
  }

  // Start initialization
  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', initGoogleSignIn);
  } else {
    initGoogleSignIn();
  }
})();
