document.addEventListener('DOMContentLoaded', () => {
  const form = document.getElementById('loginForm');
  const userIn = document.getElementById('username');
  const passIn = document.getElementById('password');
  const togglePass = document.getElementById('togglePass');
  const errorEl = document.getElementById('loginError');
  const submitBtn = document.getElementById('submitBtn');
  const subtitle = document.getElementById('formSubtitle');
  const passHint = document.getElementById('passwordHint');
  const switchRow = document.getElementById('switchRow');
  const switchText = document.getElementById('switchText');
  const switchBtn = document.getElementById('switchMode');
  const signupNote = document.getElementById('signupNote');

  // 'signin' or 'signup'; sign-up is offered only when the server allows it.
  let mode = 'signin';

  function render() {
    const up = mode === 'signup';
    subtitle.textContent = up ? 'Create an account' : 'Sign in to your account';
    submitBtn.textContent = up ? 'Create account' : 'Sign In';
    switchText.textContent = up ? 'Already have an account?' : 'No account yet?';
    switchBtn.textContent = up ? 'Sign in' : 'Create one';
    passIn.setAttribute('autocomplete', up ? 'new-password' : 'current-password');
    userIn.setAttribute('placeholder', up ? 'e.g. andy' : 'Username');
    passHint.hidden = !up;
    signupNote.hidden = !up;
    errorEl.hidden = true;
  }

  fetch('/api/auth-config')
    .then((res) => (res.ok ? res.json() : null))
    .then((cfg) => {
      if (!cfg || !cfg.registration) return;
      switchRow.hidden = false;
      if (location.hash === '#signup') {
        mode = 'signup';
        render();
      }
    })
    .catch(() => {});

  switchBtn.addEventListener('click', () => {
    mode = mode === 'signin' ? 'signup' : 'signin';
    history.replaceState(null, '', mode === 'signup' ? '#signup' : location.pathname);
    render();
    userIn.focus();
  });

  togglePass.addEventListener('click', () => {
    const isPass = passIn.getAttribute('type') === 'password';
    passIn.setAttribute('type', isPass ? 'text' : 'password');
    togglePass.textContent = isPass ? 'hide' : 'show';
    togglePass.style.color = isPass ? 'var(--text-main)' : 'var(--text-dim)';
  });

  form.addEventListener('submit', async (e) => {
    e.preventDefault();
    errorEl.hidden = true;
    errorEl.textContent = '';

    const username = userIn.value.trim();
    const password = passIn.value;
    if (!username || !password) return;

    const up = mode === 'signup';
    const idleLabel = submitBtn.textContent;
    submitBtn.disabled = true;
    submitBtn.textContent = up ? 'Creating account…' : 'Signing in…';

    try {
      const res = await fetch(up ? '/api/register' : '/api/login', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ username, password }),
      });

      const data = await res.json().catch(() => ({}));
      if (res.ok && data.ok) {
        window.location.href = '/';
        return;
      }
      errorEl.textContent = data.error || (up
        ? 'Could not create the account.'
        : 'Authentication failed. Please check your username and password.');
      errorEl.hidden = false;
      if (!up) {
        passIn.value = '';
        passIn.focus();
      }
    } catch (err) {
      errorEl.textContent = 'Unable to reach the server. Please check your connection.';
      errorEl.hidden = false;
    } finally {
      submitBtn.disabled = false;
      submitBtn.textContent = idleLabel;
    }
  });
});
