// Sign-in page: sign in, sign up (verified with an emailed code), and reset a
// forgotten password with an emailed code.
document.addEventListener('DOMContentLoaded', () => {
  const $ = (id) => document.getElementById(id);
  const form = $('loginForm');
  const nameIn = $('name');
  const emailIn = $('email');
  const codeIn = $('code');
  const passIn = $('password');
  const errorEl = $('loginError');
  const infoEl = $('formInfo');
  const submitBtn = $('submitBtn');
  const resendBtn = $('resendBtn');

  const MODES = {
    signin: { subtitle: 'Sign in to AI Web', submit: 'Sign in', busy: 'Signing in…', password: 'Password', autocomplete: 'current-password' },
    signup: { subtitle: 'Create your account', submit: 'Create account', busy: 'Sending code…', password: 'Password', autocomplete: 'new-password' },
    verify: { subtitle: 'Confirm your email', submit: 'Verify', busy: 'Verifying…' },
    forgot: { subtitle: 'Reset your password', submit: 'Send code', busy: 'Sending code…' },
    reset: { subtitle: 'Choose a new password', submit: 'Save new password', busy: 'Saving…', password: 'New password', autocomplete: 'new-password' },
  };

  let mode = 'signin';
  let features = { registration: false, passwordReset: false };
  let pendingEmail = ''; // the address the last code was sent to

  function setError(msg) {
    errorEl.textContent = msg || '';
    errorEl.hidden = !msg;
  }

  function setInfo(html) {
    infoEl.innerHTML = html || '';
    infoEl.hidden = !html;
  }

  function esc(s) {
    return s.replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
  }

  function show(next, info) {
    mode = next;
    const m = MODES[mode];
    $('formSubtitle').textContent = m.subtitle;
    submitBtn.textContent = m.submit;
    if (m.password) {
      $('passwordLabel').textContent = m.password;
      passIn.setAttribute('autocomplete', m.autocomplete);
    }
    $('passwordHint').hidden = !(mode === 'signup' || mode === 'reset');
    document.querySelectorAll('[data-modes]').forEach((el) => {
      const inMode = el.dataset.modes.split(' ').includes(mode);
      const needs = el.dataset.needs;
      el.hidden = !inMode || Boolean(needs && !features[needs]);
    });
    setError('');
    setInfo(info || '');
    if (mode === 'verify' || mode === 'reset') {
      codeIn.value = '';
      passIn.value = '';
      codeIn.focus();
    } else if (mode === 'signup') {
      nameIn.focus();
    } else {
      emailIn.focus();
    }
    history.replaceState(null, '', mode === 'signin' ? location.pathname : '#' + mode);
  }

  async function post(url, body) {
    const res = await fetch(url, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) throw new Error(data.error || 'Something went wrong. Try again.');
    return data;
  }

  const sentTo = (email, minutes) =>
    `We sent a 6-digit code to <b>${esc(email)}</b>. It is valid for ${minutes || 15} minutes; check your spam folder too.`;

  const actions = {
    async signin() {
      const email = emailIn.value.trim();
      if (!email || !passIn.value) throw new Error('Enter your email and password.');
      await post('/api/login', { email, password: passIn.value });
      location.href = '/';
    },
    async signup() {
      const name = nameIn.value.trim();
      const email = emailIn.value.trim();
      if (!name || !email || !passIn.value) throw new Error('Fill in your name, email and password.');
      const data = await post('/api/register', { name, email, password: passIn.value });
      pendingEmail = data.email || email;
      show('verify', sentTo(pendingEmail, data.expires_in_minutes));
    },
    async verify() {
      const code = codeIn.value.trim();
      if (!/^\d{6}$/.test(code)) throw new Error('The code is 6 digits.');
      await post('/api/register/verify', { email: pendingEmail, code });
      location.href = '/';
    },
    async forgot() {
      const email = emailIn.value.trim();
      if (!email) throw new Error('Enter your email.');
      const data = await post('/api/password/forgot', { email });
      pendingEmail = email.toLowerCase();
      show('reset', `If an account uses <b>${esc(pendingEmail)}</b>, we sent it a 6-digit code. It is valid for ${data.expires_in_minutes || 15} minutes.`);
    },
    async reset() {
      const code = codeIn.value.trim();
      if (!/^\d{6}$/.test(code)) throw new Error('The code is 6 digits.');
      if (passIn.value.length < 8) throw new Error('The new password needs at least 8 characters.');
      await post('/api/password/reset', { email: pendingEmail, code, password: passIn.value });
      location.href = '/';
    },
  };

  form.addEventListener('submit', async (e) => {
    e.preventDefault();
    setError('');
    const current = mode;
    submitBtn.disabled = true;
    submitBtn.textContent = MODES[current].busy;
    try {
      await actions[current]();
    } catch (err) {
      setError(err instanceof TypeError ? 'Unable to reach the server. Please check your connection.' : err.message);
      if (current === 'signin') {
        passIn.value = '';
        passIn.focus();
      }
    } finally {
      submitBtn.disabled = false;
      submitBtn.textContent = MODES[mode].submit;
    }
  });

  resendBtn.addEventListener('click', async () => {
    setError('');
    resendBtn.disabled = true;
    try {
      if (mode === 'verify') {
        const data = await post('/api/register/resend', { email: pendingEmail });
        setInfo('New code sent. ' + sentTo(pendingEmail, data.expires_in_minutes));
      } else {
        await post('/api/password/forgot', { email: pendingEmail });
        setInfo(`If an account uses <b>${esc(pendingEmail)}</b>, a new code is on its way.`);
      }
    } catch (err) {
      setError(err.message);
    } finally {
      resendBtn.disabled = false;
    }
  });

  document.querySelectorAll('[data-go]').forEach((btn) =>
    btn.addEventListener('click', () => show(btn.dataset.go)));

  $('togglePass').addEventListener('click', () => {
    const isPass = passIn.getAttribute('type') === 'password';
    passIn.setAttribute('type', isPass ? 'text' : 'password');
    $('togglePass').textContent = isPass ? 'Hide' : 'Show';
    $('togglePass').setAttribute('aria-label', isPass ? 'Hide password' : 'Show password');
  });

  const wanted = location.hash.slice(1); // read before show() rewrites the URL
  show('signin');
  fetch('/api/auth-config')
    .then((res) => (res.ok ? res.json() : null))
    .then((cfg) => {
      if (!cfg) return;
      features = { registration: !!cfg.registration, passwordReset: !!cfg.passwordReset };
      show(wanted === 'signup' && features.registration ? 'signup'
        : wanted === 'forgot' && features.passwordReset ? 'forgot' : 'signin');
    })
    .catch(() => {});
});
