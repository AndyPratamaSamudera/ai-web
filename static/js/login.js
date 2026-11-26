document.addEventListener('DOMContentLoaded', () => {
  const form = document.getElementById('loginForm');
  const userIn = document.getElementById('username');
  const passIn = document.getElementById('password');
  const togglePass = document.getElementById('togglePass');
  const errorEl = document.getElementById('loginError');
  const submitBtn = document.getElementById('submitBtn');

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

    submitBtn.disabled = true;
    submitBtn.textContent = 'Signing in…';

    try {
      const res = await fetch('/api/login', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ username, password }),
      });

      const data = await res.json().catch(() => ({}));
      if (res.ok && data.ok) {
        window.location.href = '/';
      } else {
        errorEl.textContent = data.error || 'Authentication failed. Please check your username and password.';
        errorEl.hidden = false;
        passIn.value = '';
        passIn.focus();
      }
    } catch (err) {
      errorEl.textContent = 'Unable to reach the server. Please check your connection.';
      errorEl.hidden = false;
    } finally {
      submitBtn.disabled = false;
      submitBtn.textContent = 'Sign In';
    }
  });
});
