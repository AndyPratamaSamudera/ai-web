// ============================================================
// ai-web: Minimalist, Fast, Single-Binary AI Workspace
// ============================================================

document.addEventListener('DOMContentLoaded', () => {
  // --- State ---
  let chats = [];
  let currentChatId = null;
  let currentMessages = [];
  let models = [];
  let activeModelId = 'auto';
  let attachments = [];
  let isStreaming = false;
  let streamAbortController = null;

  // --- DOM Elements ---
  const sidebar = document.getElementById('sidebar');
  const sidebarBackdrop = document.getElementById('sidebarBackdrop');
  const sidebarOpen = document.getElementById('sidebarOpen');
  const sidebarClose = document.getElementById('sidebarClose');
  const chatListEl = document.getElementById('chatList');
  const newChatBtn = document.getElementById('newChatBtn');
  const logoutBtn = document.getElementById('logoutBtn');
  const statusModelsText = document.getElementById('statusModelsText');
  const statusDbText = document.getElementById('statusDbText');
  const statusDot = document.getElementById('statusDot');
  const profileBtn = document.getElementById('profileBtn');
  const profileMenu = document.getElementById('profileMenu');
  const profileModelsBtn = document.getElementById('profileModelsBtn');
  const profileApiKeysBtn = document.getElementById('profileApiKeysBtn');

  const modelChip = document.getElementById('modelChip');
  const modelChipName = document.getElementById('modelChipName');
  const modelDropdown = document.getElementById('modelDropdown');
  const dropdownModelList = document.getElementById('dropdownModelList');
  const dropdownManageBtn = document.getElementById('dropdownManageBtn');
  const openModelsBtn = document.getElementById('openModelsBtn');
  const openApiKeysBtn = document.getElementById('openApiKeysBtn');

  const chatViewport = document.getElementById('chatViewport');
  const welcomeScreen = document.getElementById('welcomeScreen');
  const messagesContainer = document.getElementById('messagesContainer');
  const routeBanner = document.getElementById('routeBanner');
  const routeBannerText = document.getElementById('routeBannerText');
  const attachmentBar = document.getElementById('attachmentBar');
  const attachBtn = document.getElementById('attachBtn');
  const fileInput = document.getElementById('fileInput');
  const chatInput = document.getElementById('chatInput');
  const sendBtn = document.getElementById('sendBtn');

  // Modals
  const modalBackdrop = document.getElementById('modalBackdrop');
  const modelsModal = document.getElementById('modelsModal');
  const modelsModalClose = document.getElementById('modelsModalClose');
  const modelListView = document.getElementById('modelListView');
  const modelFormView = document.getElementById('modelFormView');
  const modelFormHeaderTitle = document.getElementById('modelsModalTitle');
  const btnAddModel = document.getElementById('btnAddModel');
  const btnCancelModelForm = document.getElementById('btnCancelModelForm');
  const btnCopyCurl = document.getElementById('btnCopyCurl');
  const curlSnippetCode = document.getElementById('curlSnippetCode');
  const modelCardsContainer = document.getElementById('modelCardsContainer');
  const modelForm = document.getElementById('modelForm');
  const modelFormStatus = document.getElementById('modelFormStatus');
  const btnTestModelForm = document.getElementById('btnTestModelForm');
  const editModelOldId = document.getElementById('editModelOldId');

  const apiKeysModal = document.getElementById('apiKeysModal');
  const apiKeysModalClose = document.getElementById('apiKeysModalClose');
  const createKeyForm = document.getElementById('createKeyForm');
  const keyNameInput = document.getElementById('keyNameInput');
  const keyCreatedBanner = document.getElementById('keyCreatedBanner');
  const rawKeyInput = document.getElementById('rawKeyInput');
  const btnCopyKey = document.getElementById('btnCopyKey');
  const keyListContainer = document.getElementById('keyListContainer');

  // --- Initial Setup ---
  initApp();

  async function initApp() {
    closeAllModals();
    setupEventListeners();
    await Promise.all([loadModels(), loadChats(), checkHealth()]);
  }

  function closeAllModals() {
    if (modelsModal) {
      modelsModal.hidden = true;
      modelsModal.style.display = 'none';
    }
    if (apiKeysModal) {
      apiKeysModal.hidden = true;
      apiKeysModal.style.display = 'none';
    }
    if (modalBackdrop) {
      modalBackdrop.hidden = true;
      modalBackdrop.style.display = 'none';
    }
    if (modelDropdown) {
      modelDropdown.hidden = true;
      modelDropdown.style.display = 'none';
    }
    closeProfileMenu();
  }

  function closeProfileMenu() {
    if (profileMenu) profileMenu.hidden = true;
    if (profileBtn) profileBtn.setAttribute('aria-expanded', 'false');
  }

  function openModal(modal) {
    closeAllModals();
    modal.hidden = false;
    modal.style.display = 'flex';
    modalBackdrop.hidden = false;
    modalBackdrop.style.display = 'block';
  }

  // --- Event Listeners ---
  function setupEventListeners() {
    // Sidebar
    sidebarOpen.addEventListener('click', () => {
      sidebar.classList.add('open');
      sidebarBackdrop.classList.add('open');
    });
    sidebarClose.addEventListener('click', closeSidebar);
    sidebarBackdrop.addEventListener('click', () => {
      closeSidebar();
      closeAllModals();
    });

    newChatBtn.addEventListener('click', () => {
      startNewChat();
      closeSidebar();
    });

    logoutBtn.addEventListener('click', handleLogout);

    // Profile Menu
    profileBtn.addEventListener('click', (e) => {
      e.stopPropagation();
      const wasOpen = !profileMenu.hidden;
      closeAllModals();
      if (!wasOpen) {
        profileMenu.hidden = false;
        profileBtn.setAttribute('aria-expanded', 'true');
      }
    });
    document.addEventListener('click', (e) => {
      if (!profileBtn.contains(e.target) && !profileMenu.contains(e.target)) closeProfileMenu();
    });
    profileModelsBtn.addEventListener('click', (e) => {
      e.stopPropagation();
      openModal(modelsModal);
      switchModelTab('list');
      closeSidebar();
    });
    profileApiKeysBtn.addEventListener('click', (e) => {
      e.stopPropagation();
      openModal(apiKeysModal);
      loadApiKeys();
      closeSidebar();
    });

    // Model Selector Dropdown
    modelChip.addEventListener('click', (e) => {
      e.stopPropagation();
      const isVisible = modelDropdown.style.display === 'flex' || (!modelDropdown.hidden && modelDropdown.style.display !== 'none');
      closeAllModals();
      if (!isVisible) {
        modelDropdown.hidden = false;
        modelDropdown.style.display = 'flex';
      }
    });

    document.addEventListener('click', (e) => {
      if (!modelChip.contains(e.target) && !modelDropdown.contains(e.target)) {
        modelDropdown.hidden = true;
        modelDropdown.style.display = 'none';
      }
    });

    dropdownManageBtn.addEventListener('click', (e) => {
      e.stopPropagation();
      openModal(modelsModal);
      switchModelTab('list');
    });

    // Navigation Modals
    openModelsBtn.addEventListener('click', (e) => {
      e.stopPropagation();
      openModal(modelsModal);
      switchModelTab('list');
    });
    modelsModalClose.addEventListener('click', (e) => {
      e.stopPropagation();
      closeAllModals();
    });

    openApiKeysBtn.addEventListener('click', (e) => {
      e.stopPropagation();
      openModal(apiKeysModal);
      loadApiKeys();
    });
    apiKeysModalClose.addEventListener('click', (e) => {
      e.stopPropagation();
      closeAllModals();
    });

    modalBackdrop.addEventListener('click', closeAllModals);

    // Escape Key to close all modals
    document.addEventListener('keydown', (e) => {
      if (e.key === 'Escape') {
        closeAllModals();
        closeSidebar();
      }
    });

    // Model Modal Views
    btnAddModel.addEventListener('click', () => {
      resetModelForm();
      switchModelTab('form');
    });
    btnCancelModelForm.addEventListener('click', () => switchModelTab('list'));

    // Curl snippet uses PUBLIC_URL from the server (.env), falling back to this page's origin
    renderCurlSnippet(window.location.origin);
    fetch('/api/me')
      .then((res) => (res.ok ? res.json() : null))
      .then((me) => {
        if (me && me.publicUrl) renderCurlSnippet(me.publicUrl);
        if (me && me.user) renderProfile(me);
      })
      .catch(() => {});

    // Copy curl snippet
    btnCopyCurl.addEventListener('click', async () => {
      await copyText(curlSnippetCode.value.trim());
      btnCopyCurl.textContent = 'Copied';
      btnCopyCurl.classList.add('copied');
      setTimeout(() => {
        btnCopyCurl.textContent = 'Copy';
        btnCopyCurl.classList.remove('copied');
      }, 2000);
    });

    // Model Form Actions
    modelForm.addEventListener('submit', handleSaveModel);
    btnTestModelForm.addEventListener('click', handleTestModelInForm);

    // API Keys Form
    createKeyForm.addEventListener('submit', handleCreateApiKey);
    btnCopyKey.addEventListener('click', () => {
      rawKeyInput.select();
      copyText(rawKeyInput.value);
      btnCopyKey.textContent = 'Copied';
      setTimeout(() => (btnCopyKey.textContent = 'Copy'), 2000);
    });

    // Composer & Input
    chatInput.addEventListener('input', () => {
      chatInput.style.height = 'auto';
      chatInput.style.height = Math.min(chatInput.scrollHeight, 160) + 'px';
      updateSendBtnState();
    });

    chatInput.addEventListener('keydown', (e) => {
      if (e.key === 'Enter' && !e.shiftKey) {
        e.preventDefault();
        sendMessage();
      }
    });

    sendBtn.addEventListener('click', () => {
      if (isStreaming) {
        if (streamAbortController) streamAbortController.abort();
      } else {
        sendMessage();
      }
    });

    // Attachments
    attachBtn.addEventListener('click', () => fileInput.click());
    fileInput.addEventListener('change', handleFileSelected);

    // Quick Prompts on Welcome Screen
    document.querySelectorAll('.prompt-card').forEach((card) => {
      card.addEventListener('click', () => {
        const text = card.getAttribute('data-prompt');
        chatInput.value = text;
        chatInput.style.height = 'auto';
        chatInput.style.height = chatInput.scrollHeight + 'px';
        sendMessage();
      });
    });
  }

  function closeSidebar() {
    sidebar.classList.remove('open');
    sidebarBackdrop.classList.remove('open');
  }

  function updateSendBtnState() {
    const hasText = chatInput.value.trim().length > 0;
    const hasFiles = attachments.length > 0;
    sendBtn.disabled = !hasText && !hasFiles && !isStreaming;
  }

  function renderProfile(me) {
    const name = me.display || me.user;
    const email = me.email && me.email !== name ? me.email : '';
    document.getElementById('accountName').textContent = name;
    document.getElementById('accountEmail').textContent = email;
    document.getElementById('profileMenuName').textContent = name;
    document.getElementById('profileMenuEmail').textContent = email;
    document.getElementById('profileAvatar').textContent = (name.trim()[0] || '?');
    profileBtn.title = email ? `${name} (${email})` : name;
  }

  // --- Health & Connection Check ---
  async function checkHealth() {
    try {
      const res = await fetch('/api/health');
      const data = await res.json();
      statusDbText.textContent = data.ok ? 'Online' : 'Offline';
      statusDot.className = `status-dot ${data.ok ? 'online' : 'offline'}`;
    } catch {
      statusDbText.textContent = 'Offline';
      statusDot.className = 'status-dot offline';
    }
  }

  // --- Authentication ---
  async function handleLogout() {
    try {
      await fetch('/api/logout', { method: 'POST' });
    } finally {
      window.location.href = '/login.html';
    }
  }

  // --- Models Management ---
  async function loadModels() {
    try {
      const res = await fetch('/api/models');
      if (res.ok) {
        models = await res.json();
        renderModelSelector();
        renderModelCards();
        statusModelsText.textContent = `${models.length} model${models.length === 1 ? '' : 's'}`;
      }
    } catch (e) {
      console.error('Error loading models:', e);
    }
  }

  function renderModelSelector() {
    dropdownModelList.innerHTML = '';

    // Auto option
    const autoBtn = document.createElement('button');
    autoBtn.type = 'button';
    autoBtn.className = `dropdown-item ${activeModelId === 'auto' ? 'active' : ''}`;
    autoBtn.innerHTML = `<span>Auto (Smart Router)</span>`;
    autoBtn.addEventListener('click', () => selectModel('auto'));
    dropdownModelList.appendChild(autoBtn);

    // List each model
    models.forEach((m) => {
      const item = document.createElement('button');
      item.type = 'button';
      item.className = `dropdown-item ${activeModelId === m.id ? 'active' : ''}`;
      item.innerHTML = `<span>${escapeHTML(m.name)}</span>`;
      item.addEventListener('click', () => selectModel(m.id));
      dropdownModelList.appendChild(item);
    });

    updateModelChipDisplay();
  }

  function selectModel(id) {
    activeModelId = id;
    closeAllModals();
    renderModelSelector();
  }

  function updateModelChipDisplay() {
    if (activeModelId === 'auto') {
      modelChipName.textContent = 'Auto';
    } else {
      const found = models.find((m) => m.id === activeModelId);
      modelChipName.textContent = found ? found.name : activeModelId;
    }
  }

  const ICONS = {
    test: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 19V5"/><path d="M5 12l7-7 7 7"/></svg>',
    edit: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M17 3a2.83 2.83 0 1 1 4 4L7.5 20.5 2 22l1.5-5.5Z"/><path d="m15 5 4 4"/></svg>',
    trash: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M3 6h18"/><path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6"/><path d="M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"/><path d="M10 11v6"/><path d="M14 11v6"/></svg>',
  };

  function renderModelCards() {
    modelCardsContainer.innerHTML = '';
    if (models.length === 0) {
      modelCardsContainer.innerHTML = `<div class="empty-state"><b>No models yet</b>Click "Add model" and connect a provider with your own API key (OpenAI, Anthropic, Gemini, Groq, OpenRouter, …).</div>`;
      return;
    }

    models.forEach((m) => {
      const card = document.createElement('div');
      card.className = 'model-card-item';
      const caps = (m.capabilities || []).filter((c) => c !== 'text');
      card.innerHTML = `
        <span class="model-avatar" aria-hidden="true">${escapeHTML(((m.vendor || m.name || '?').trim()[0] || '?').toUpperCase())}</span>
        <div class="model-card-info">
          <div class="model-card-title">${escapeHTML(m.name)}</div>
          <div class="model-card-meta">
            <span>${escapeHTML(m.vendor || 'Custom')}</span>
            <span class="fmt-badge">${escapeHTML(m.api_format)}</span>
            ${caps.map((c) => `<span class="cap-badge">${escapeHTML(c)}</span>`).join('')}
          </div>
        </div>
        <div class="model-card-actions">
          <button type="button" class="action-icon-btn btn-test" data-action="test" title="Test connection" aria-label="Test connection">${ICONS.test}</button>
          <button type="button" class="action-icon-btn btn-edit" data-action="edit" title="Edit" aria-label="Edit">${ICONS.edit}</button>
          <button type="button" class="action-icon-btn btn-delete" data-action="delete" title="Delete" aria-label="Delete">${ICONS.trash}</button>
        </div>
      `;

      card.querySelector('[data-action="test"]').addEventListener('click', () => testModelConnection(m.id, card));
      card.querySelector('[data-action="edit"]').addEventListener('click', () => populateEditModel(m));
      card.querySelector('[data-action="delete"]').addEventListener('click', () => deleteModel(m.id));

      modelCardsContainer.appendChild(card);
    });
  }

  async function testModelConnection(modelId, cardEl) {
    const testBtn = cardEl.querySelector('[data-action="test"]');
    if (testBtn.disabled) return;
    testBtn.disabled = true;
    testBtn.classList.remove('ok', 'failed');
    testBtn.classList.add('running');
    testBtn.title = 'Testing…';

    try {
      const res = await fetch('/api/models/test', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ id: modelId }),
      });
      const data = await res.json();
      testBtn.classList.remove('running');
      if (data.ok) {
        testBtn.classList.add('ok');
        testBtn.title = 'Connection OK';
      } else {
        testBtn.classList.add('failed');
        testBtn.title = `Failed: ${data.error || 'Unknown error'}`;
        alert(`Connection failed: ${data.error || 'Unknown error'}`);
      }
    } catch (err) {
      testBtn.classList.remove('running');
      testBtn.classList.add('failed');
      testBtn.title = `Error: ${err.message}`;
    } finally {
      setTimeout(() => {
        testBtn.classList.remove('running', 'ok', 'failed');
        testBtn.title = 'Test connection';
        testBtn.disabled = false;
      }, 3000);
    }
  }

  function switchModelTab(view) {
    const showForm = view === 'form';
    modelListView.hidden = showForm;
    modelFormView.hidden = !showForm;
    if (!showForm) modelFormHeaderTitle.textContent = 'Models';
    modelsModal.querySelector('.modal-body').scrollTop = 0;
  }

  function resetModelForm() {
    editModelOldId.value = '';
    modelForm.reset();
    modelFormStatus.hidden = true;
    modelFormStatus.style.display = 'none';
    document.getElementById('btnSaveModelForm').textContent = 'Save model';
    modelFormHeaderTitle.textContent = 'Add model';
    document.getElementById('formModelId').disabled = false;
  }

  function populateEditModel(m) {
    resetModelForm();
    editModelOldId.value = m.id;
    document.getElementById('formModelId').value = m.id;
    document.getElementById('formModelName').value = m.name;
    document.getElementById('formModelVendor').value = m.vendor || '';
    document.getElementById('formModelFormat').value = m.api_format || 'openai';
    document.getElementById('formBaseUrl').value = m.base_url || '';
    document.getElementById('formApiModel').value = m.api_model || '';

    // Checkboxes
    const caps = m.capabilities || ['text'];
    document.querySelectorAll('input[name="caps"]').forEach((cb) => {
      cb.checked = caps.includes(cb.value);
    });

    document.getElementById('btnSaveModelForm').textContent = 'Update model';
    modelFormHeaderTitle.textContent = 'Edit model';
    switchModelTab('form');
  }

  async function handleTestModelInForm() {
    const apiFormat = document.getElementById('formModelFormat').value;
    const baseURL = document.getElementById('formBaseUrl').value.trim();
    const apiKey = document.getElementById('formApiKey').value.trim();
    const apiModel = document.getElementById('formApiModel').value.trim();
    const id = document.getElementById('formModelId').value.trim();

    if (!baseURL) {
      showFormStatus('Base URL is required for testing', false);
      return;
    }

    const testTools = !!document.querySelector('input[name="caps"][value="tools"]:checked');

    btnTestModelForm.disabled = true;
    btnTestModelForm.textContent = 'Testing…';
    showFormStatus(testTools ? 'Pinging provider and testing tool calling…' : 'Pinging provider…', true);

    try {
      const res = await fetch('/api/models/test', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          id,
          api_format: apiFormat,
          base_url: baseURL,
          api_key: apiKey,
          api_model: apiModel,
          tools: testTools,
        }),
      });
      const data = await res.json();
      if (data.ok && data.toolCall) {
        showFormStatus(`Connection successful! Tool call: ${data.toolCall}`, true);
      } else if (data.ok) {
        showFormStatus(`Connection successful! Response: "${data.sample || 'OK'}"`, true);
      } else {
        showFormStatus(`Connection failed: ${data.error || 'No response'}`, false);
      }
    } catch (e) {
      showFormStatus(`Could not reach server: ${e.message}`, false);
    } finally {
      btnTestModelForm.disabled = false;
      btnTestModelForm.textContent = 'Test Connection';
    }
  }

  async function handleSaveModel(e) {
    e.preventDefault();

    const oldId = editModelOldId.value;
    const id = document.getElementById('formModelId').value.trim();
    const name = document.getElementById('formModelName').value.trim();
    const vendor = document.getElementById('formModelVendor').value.trim();
    const apiFormat = document.getElementById('formModelFormat').value;
    const baseURL = document.getElementById('formBaseUrl').value.trim();
    const apiKey = document.getElementById('formApiKey').value.trim();
    const apiModel = document.getElementById('formApiModel').value.trim();

    const caps = [];
    document.querySelectorAll('input[name="caps"]:checked').forEach((cb) => caps.push(cb.value));

    const payload = {
      id,
      name,
      vendor: vendor || 'Custom',
      api_format: apiFormat,
      base_url: baseURL,
      capabilities: caps.length ? caps : ['text'],
    };
    if (apiKey) payload.api_key = apiKey;
    if (apiModel) payload.api_model = apiModel;

    const isEdit = Boolean(oldId);
    const url = isEdit ? `/api/models/${encodeURIComponent(oldId)}` : '/api/models';
    const method = isEdit ? 'PATCH' : 'POST';

    try {
      const res = await fetch(url, {
        method,
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload),
      });

      const data = await res.json();
      if (res.ok) {
        await loadModels();
        switchModelTab('list');
      } else {
        showFormStatus(data.error || 'Failed to save model', false);
      }
    } catch (e) {
      showFormStatus('Error: ' + e.message, false);
    }
  }

  async function deleteModel(id) {
    if (!confirm(`Delete model "${id}"?`)) return;
    try {
      const res = await fetch(`/api/models/${encodeURIComponent(id)}`, { method: 'DELETE' });
      if (res.ok) {
        if (activeModelId === id) activeModelId = 'auto';
        await loadModels();
      }
    } catch (e) {
      console.error(e);
    }
  }

  function showFormStatus(msg, isSuccess) {
    modelFormStatus.textContent = msg;
    modelFormStatus.className = `form-status ${isSuccess ? 'success' : 'error'}`;
    modelFormStatus.hidden = false;
    modelFormStatus.style.display = 'block';
  }

  // --- API Keys Management ---
  async function loadApiKeys() {
    try {
      const res = await fetch('/api/api-keys');
      if (res.ok) {
        const keys = await res.json();
        renderApiKeyList(keys);
      }
    } catch (e) {
      console.error('Error loading API keys:', e);
    }
  }

  function renderApiKeyList(keys) {
    keyListContainer.innerHTML = '';
    if (!keys || keys.length === 0) {
      keyListContainer.innerHTML = `<div class="empty-state">No active keys yet.</div>`;
      return;
    }

    keys.forEach((k) => {
      const item = document.createElement('div');
      item.className = 'key-item';
      item.innerHTML = `
        <span class="key-icon" aria-hidden="true"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="7.5" cy="15.5" r="4.5"/><path d="m10.7 12.3 9.8-9.8"/><path d="m17 6 3 3"/><path d="m15 8 2 2"/></svg></span>
        <div class="key-info">
          <div class="key-title">${escapeHTML(k.name)}</div>
          <div class="key-prefix">${escapeHTML(k.key_prefix)} · ${new Date(k.created_at).toLocaleDateString()}</div>
        </div>
        <button type="button" class="action-icon-btn btn-delete" data-id="${k.id}" title="Delete" aria-label="Delete">${ICONS.trash}</button>
      `;
      item.querySelector('button').addEventListener('click', () => deleteApiKey(k.id));
      keyListContainer.appendChild(item);
    });
  }

  async function handleCreateApiKey(e) {
    e.preventDefault();
    const name = keyNameInput.value.trim();
    if (!name) return;

    try {
      const res = await fetch('/api/api-keys', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ name }),
      });
      const data = await res.json();
      if (res.ok) {
        keyNameInput.value = '';
        rawKeyInput.value = data.raw_key;
        keyCreatedBanner.hidden = false;
        keyCreatedBanner.style.display = 'block';
        await loadApiKeys();
      }
    } catch (e) {
      console.error(e);
    }
  }

  async function deleteApiKey(id) {
    if (!confirm('Delete this API key?')) return;
    try {
      const res = await fetch(`/api/api-keys/${encodeURIComponent(id)}`, { method: 'DELETE' });
      if (res.ok) await loadApiKeys();
    } catch (e) {
      console.error(e);
    }
  }

  // --- Chats & History ---
  async function loadChats() {
    try {
      const res = await fetch('/api/chats');
      if (res.ok) {
        chats = await res.json();
        renderChatList();
      }
    } catch (e) {
      console.error('Error loading chats:', e);
    }
  }

  function renderChatList() {
    chatListEl.innerHTML = '';
    if (chats.length === 0) {
      chatListEl.innerHTML = `<div class="chat-empty">No chats yet. Start one above.</div>`;
      return;
    }

    chats.forEach((c) => {
      const item = document.createElement('div');
      item.className = `chat-item ${currentChatId === c.id ? 'active' : ''}`;
      item.innerHTML = `
        <span class="chat-item-title">${escapeHTML(c.title)}</span>
        <button type="button" class="chat-item-del" title="Delete chat" aria-label="Delete chat"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round"><path d="M6 6l12 12M18 6 6 18"/></svg></button>
      `;

      item.addEventListener('click', (e) => {
        if (e.target.closest('.chat-item-del')) return;
        selectChat(c.id);
        closeSidebar();
      });

      item.querySelector('.chat-item-del').addEventListener('click', (e) => {
        e.stopPropagation();
        deleteChat(c.id);
      });

      chatListEl.appendChild(item);
    });
  }

  async function selectChat(id) {
    if (currentChatId === id) return;
    currentChatId = id;
    renderChatList();

    try {
      const res = await fetch(`/api/chats/${encodeURIComponent(id)}`);
      if (res.ok) {
        const detail = await res.json();
        currentMessages = detail.messages || [];
        renderMessagesView();
      }
    } catch (e) {
      console.error('Error fetching chat detail:', e);
    }
  }

  function startNewChat() {
    currentChatId = null;
    currentMessages = [];
    routeBanner.hidden = true;
    routeBanner.style.display = 'none';
    renderChatList();
    renderMessagesView();
    chatInput.focus();
  }

  async function deleteChat(id) {
    if (!confirm('Delete this chat?')) return;
    try {
      const res = await fetch(`/api/chats/${encodeURIComponent(id)}`, { method: 'DELETE' });
      if (res.ok) {
        if (currentChatId === id) {
          startNewChat();
        }
        await loadChats();
      }
    } catch (e) {
      console.error(e);
    }
  }

  // --- Rendering Messages ---
  function renderMessagesView() {
    if (!currentMessages || currentMessages.length === 0) {
      welcomeScreen.hidden = false;
      welcomeScreen.style.display = 'block';
      messagesContainer.innerHTML = '';
      return;
    }

    welcomeScreen.hidden = true;
    welcomeScreen.style.display = 'none';
    messagesContainer.innerHTML = '';

    currentMessages.forEach((msg) => {
      appendMessageToDOM(msg);
    });

    scrollChatToBottom();
  }

  function appendMessageToDOM(msg) {
    const row = document.createElement('div');
    row.className = `msg-row ${msg.role}`;

    let metaHTML = '';
    if (msg.role === 'assistant') {
      const modelLabel = msg.model || 'AI';
      metaHTML = `<div class="msg-meta"><img class="msg-avatar" src="img/logo.svg" alt="" width="26" height="26" /><span class="msg-model-tag">${escapeHTML(modelLabel)}</span></div>`;
    }

    const bubble = document.createElement('div');
    bubble.className = 'msg-bubble';

    if (msg.role === 'user') {
      bubble.textContent = msg.text || '';
    } else {
      bubble.innerHTML = renderMarkdown(msg.text || '');
      setupCopyButtons(bubble);
    }

    row.innerHTML = metaHTML;
    row.appendChild(bubble);
    messagesContainer.appendChild(row);

    return bubble;
  }

  function scrollChatToBottom() {
    chatViewport.scrollTop = chatViewport.scrollHeight;
  }

  // --- File Attachments ---
  function handleFileSelected(e) {
    const files = Array.from(e.target.files);
    if (!files.length) return;

    files.forEach((file) => {
      const reader = new FileReader();
      reader.onload = () => {
        const base64Data = reader.result.split(',')[1];
        attachments.push({
          name: file.name,
          mime: file.type || 'application/octet-stream',
          data: base64Data,
        });
        renderAttachmentBar();
        updateSendBtnState();
      };
      reader.readAsDataURL(file);
    });

    fileInput.value = '';
  }

  function renderAttachmentBar() {
    if (attachments.length === 0) {
      attachmentBar.hidden = true;
      attachmentBar.style.display = 'none';
      attachmentBar.innerHTML = '';
      return;
    }

    attachmentBar.hidden = false;
    attachmentBar.style.display = 'flex';
    attachmentBar.innerHTML = '';

    attachments.forEach((att, idx) => {
      const chip = document.createElement('div');
      chip.className = 'attachment-chip';
      chip.innerHTML = `
        <span>${escapeHTML(att.name)}</span>
        <button type="button" class="attachment-chip-remove" aria-label="Remove">✕</button>
      `;
      chip.querySelector('.attachment-chip-remove').addEventListener('click', () => {
        attachments.splice(idx, 1);
        renderAttachmentBar();
        updateSendBtnState();
      });
      attachmentBar.appendChild(chip);
    });
  }

  // --- Chat Streaming & Sending ---
  async function sendMessage() {
    const text = chatInput.value.trim();
    if ((!text && attachments.length === 0) || isStreaming) return;

    welcomeScreen.hidden = true;
    welcomeScreen.style.display = 'none';

    // Attachments for this message
    const currentAtts = [...attachments];
    attachments = [];
    renderAttachmentBar();

    // User Message Object
    const userMsg = {
      role: 'user',
      text: text,
      files: currentAtts,
    };
    currentMessages.push(userMsg);
    appendMessageToDOM(userMsg);

    chatInput.value = '';
    chatInput.style.height = 'auto';
    updateSendBtnState();
    scrollChatToBottom();

    // Prepare assistant placeholder
    isStreaming = true;
    sendBtn.textContent = 'Stop';
    sendBtn.classList.add('is-stop');
    sendBtn.disabled = false;

    const assistantMsg = {
      role: 'assistant',
      text: '',
      model: activeModelId === 'auto' ? 'Auto' : activeModelId,
    };
    currentMessages.push(assistantMsg);

    const assistantBubble = appendMessageToDOM(assistantMsg);
    assistantBubble.innerHTML = '<span class="typing-dot"></span>';

    streamAbortController = new AbortController();

    // Prepare history payload for API
    const historyPayload = currentMessages.slice(0, -1).map((m) => ({
      role: m.role,
      content: m.text,
      files: m.files,
    }));

    try {
      const res = await fetch('/api/chat', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          model: activeModelId,
          messages: historyPayload,
        }),
        signal: streamAbortController.signal,
      });

      if (!res.ok) {
        const errJson = await res.json().catch(() => ({}));
        throw new Error(errJson.error || `HTTP ${res.status}`);
      }

      const reader = res.body.getReader();
      const decoder = new TextDecoder('utf-8');
      let buffer = '';

      while (true) {
        const { value, done } = await reader.read();
        if (done) break;

        buffer += decoder.decode(value, { stream: true });
        const lines = buffer.split('\n\n');
        buffer = lines.pop(); // remainder

        for (const block of lines) {
          if (!block.trim()) continue;

          let eventName = '';
          let dataStr = '';

          const parts = block.split('\n');
          for (const line of parts) {
            if (line.startsWith('event:')) eventName = line.slice(6).trim();
            else if (line.startsWith('data:')) {
              if (dataStr) dataStr += '\n';
              dataStr += line.slice(5).trim();
            }
          }

          if (eventName === 'route') {
            try {
              const routeInfo = JSON.parse(dataStr);
              routeBannerText.textContent = routeInfo.fallback
                ? `Fallback: ${routeInfo.modelName} (previous model failed)`
                : `Auto-route: ${routeInfo.modelName} (${routeInfo.reason})`;
              routeBanner.hidden = false;
              routeBanner.style.display = 'flex';
              assistantMsg.model = routeInfo.modelName;
              const metaEl = assistantBubble.parentElement.querySelector('.msg-model-tag');
              if (metaEl) metaEl.textContent = routeInfo.modelName;
            } catch {}
          } else if (eventName === 'delta') {
            try {
              const delta = JSON.parse(dataStr);
              if (delta.text) {
                assistantMsg.text += delta.text;
                assistantBubble.innerHTML = renderMarkdown(assistantMsg.text) + '<span class="typing-dot"></span>';
                setupCopyButtons(assistantBubble);
                scrollChatToBottom();
              }
            } catch {}
          } else if (eventName === 'done') {
            try {
              const doneData = JSON.parse(dataStr);
              if (doneData.modelName) {
                assistantMsg.model = doneData.modelName;
                const metaEl = assistantBubble.parentElement.querySelector('.msg-model-tag');
                if (metaEl) metaEl.textContent = doneData.modelName;
              }
            } catch {}
          } else if (eventName === 'error') {
            try {
              const errData = JSON.parse(dataStr);
              assistantMsg.text += `\n\n[Error: ${errData.error}]`;
            } catch {}
          }
        }
      }

      // Finish rendering markdown cleanly without typing dot
      assistantBubble.innerHTML = renderMarkdown(assistantMsg.text);
      setupCopyButtons(assistantBubble);

      // Persist to database
      await saveChatToDatabase(userMsg, assistantMsg);
    } catch (err) {
      if (err.name !== 'AbortError') {
        assistantBubble.innerHTML = `<span class="msg-error">Failed to load response: ${escapeHTML(err.message)}</span>`;
      } else {
        assistantBubble.innerHTML = renderMarkdown(assistantMsg.text);
        setupCopyButtons(assistantBubble);
      }
    } finally {
      isStreaming = false;
      streamAbortController = null;
      sendBtn.textContent = 'Send';
      sendBtn.classList.remove('is-stop');
      updateSendBtnState();
      scrollChatToBottom();
    }
  }

  async function saveChatToDatabase(userMsg, assistantMsg) {
    if (!currentChatId) {
      currentChatId = Date.now().toString(36) + Math.random().toString(36).slice(2, 6);
    }

    const title = userMsg.text.slice(0, 40) || 'New chat';

    try {
      await fetch(`/api/chats/${encodeURIComponent(currentChatId)}/messages`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          title,
          messages: [
            { role: 'user', text: userMsg.text, files: userMsg.files },
            { role: 'assistant', text: assistantMsg.text, model: assistantMsg.model },
          ],
        }),
      });
      await loadChats();
    } catch (e) {
      console.error('Failed saving messages to DB:', e);
    }
  }

  // --- Minimalist Markdown Parser ---
  function renderMarkdown(raw) {
    if (!raw) return '';

    let text = raw;

    // Code blocks ```lang\ncode\n```
    const codeBlocks = [];
    text = text.replace(/```([a-zA-Z0-9_-]*)\n([\s\S]*?)```/g, (match, lang, code) => {
      const placeholder = `__CODE_BLOCK_${codeBlocks.length}__`;
      codeBlocks.push({ lang: lang || 'code', code: escapeHTML(code.trimEnd()) });
      return placeholder;
    });

    // Inline code `code`
    text = text.replace(/`([^`]+)`/g, (match, code) => `<code>${escapeHTML(code)}</code>`);

    // Headings (slim weight, minimalist sizes)
    text = text.replace(/^### (.*$)/gim, '<h3>$1</h3>');
    text = text.replace(/^## (.*$)/gim, '<h2>$1</h2>');
    text = text.replace(/^# (.*$)/gim, '<h1>$1</h1>');

    // Bold & Italic (bold styled via css to slim medium weight 450)
    text = text.replace(/\*\*(.*?)\*\*/g, '<strong>$1</strong>');
    text = text.replace(/\*(.*?)\*/g, '<em>$1</em>');

    // Blockquotes
    text = text.replace(/^\> (.*$)/gim, '<blockquote>$1</blockquote>');

    // Unordered lists
    text = text.replace(/^\s*[-*]\s+(.*$)/gim, '<li>$1</li>');
    text = text.replace(/(<li>.*<\/li>)/gims, '<ul>$1</ul>');

    // Paragraphs & Line Breaks
    const paragraphs = text.split(/\n{2,}/);
    text = paragraphs
      .map((p) => {
        p = p.trim();
        if (p.startsWith('<h') || p.startsWith('<ul>') || p.startsWith('<blockquote>') || p.startsWith('__CODE_BLOCK_')) {
          return p;
        }
        return `<p>${p.replace(/\n/g, '<br/>')}</p>`;
      })
      .join('');

    // Restore Code Blocks
    codeBlocks.forEach((block, idx) => {
      const html = `
        <div class="code-block-wrap">
          <div class="code-header">
            <span>${escapeHTML(block.lang)}</span>
            <button type="button" class="btn-copy-code" data-code="${encodeURIComponent(block.code)}">copy</button>
          </div>
          <pre><code>${block.code}</code></pre>
        </div>
      `;
      text = text.replace(`__CODE_BLOCK_${idx}__`, html);
    });

    return text;
  }

  function setupCopyButtons(container) {
    container.querySelectorAll('.btn-copy-code').forEach((btn) => {
      btn.onclick = () => {
        const code = decodeURIComponent(btn.getAttribute('data-code'));
        navigator.clipboard.writeText(code);
        btn.textContent = 'copied';
        setTimeout(() => (btn.textContent = 'copy'), 2000);
      };
    });
  }

  function renderCurlSnippet(baseUrl) {
    const url = String(baseUrl || '').replace(/\/+$/, '');
    curlSnippetCode.value = [
      `curl -N -X POST ${url}/api/chat \\`,
      `  -H "Api-Key: aih_..." \\`,
      `  -H "Content-Type: application/json" \\`,
      `  -d '{"conversationId":"my-terminal","messages":[{"role":"user","content":"Hello"}]}'`,
    ].join('\n');
  }

  async function copyText(text) {
    try {
      await navigator.clipboard.writeText(text);
    } catch {
      const ta = document.createElement('textarea');
      ta.value = text;
      ta.style.position = 'fixed';
      ta.style.opacity = '0';
      document.body.appendChild(ta);
      ta.select();
      document.execCommand('copy');
      ta.remove();
    }
  }

  function escapeHTML(str) {
    if (!str) return '';
    return str
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;')
      .replace(/'/g, '&#39;');
  }
});
