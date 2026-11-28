// ASK web UI.
//
// Security notes:
//  - All dynamic content is built with createElement/textContent (see h()).
//    Nothing derived from server data is ever parsed as HTML, and no
//    inline event handlers are used: every interaction goes through the
//    delegated listeners at the bottom of this file, keyed by data-action /
//    data-change / data-submit attributes.
//  - Every API request carries the per-launch token the server embedded in
//    <meta name="ask-api-token">.
'use strict';

(() => {
    const API_TOKEN = (document.querySelector('meta[name="ask-api-token"]') || {}).content || '';
    const VIEWS = ['dashboard', 'skills', 'repos', 'agents', 'settings'];
    const SEARCH_DEBOUNCE_MS = 300;

    // ------------------------------------------------------------------
    // Preferences (localStorage may be unavailable, e.g. in private mode)
    // ------------------------------------------------------------------
    const prefs = {
        get(key, fallback) {
            try {
                const v = window.localStorage.getItem(key);
                return v === null ? fallback : v;
            } catch (_) {
                return fallback;
            }
        },
        set(key, value) {
            try { window.localStorage.setItem(key, String(value)); } catch (_) { /* ignore */ }
        },
        clear() {
            try { window.localStorage.clear(); } catch (_) { /* ignore */ }
        },
    };

    const state = {
        view: VIEWS.includes(prefs.get('ask-current-view', '')) ? prefs.get('ask-current-view') : 'dashboard',
        viewMode: prefs.get('ask-view-mode', 'grid') === 'list' ? 'list' : 'grid',
        skillTab: 'installed',
        skills: [],
        skillsLoaded: false,
        repos: [],
        stats: {},
        config: null,
        query: '',
        searchController: null,
        searchTimer: null,
        detailSkill: null,
        filesLoadedFor: null,
        scanned: [],
        pending: 0,
        settings: {
            theme: prefs.get('ask-theme', 'system'),
            language: prefs.get('ask-lang', 'en') === 'zh' ? 'zh' : 'en',
            refreshInterval: parseInt(prefs.get('ask-refresh-interval', '300000'), 10) || 0,
        },
        autoRefreshTimer: null,
    };

    const translations = {
        en: {
            dashboard: 'Dashboard',
            skills: 'Skills',
            repos: 'Repositories',
            agents: 'Agents',
            settings: 'Settings',
            dashboard_title: 'Welcome to ASK',
            dashboard_desc: 'Overview of your agent skills environment.',
            installed_skills: 'Installed skills',
            configured_repos: 'Configured repos',
            synced_repos: 'Synced repos',
            quick_actions: 'Quick Actions',
            installed_skills_title: 'Installed Skills',
            skills_title: 'Skills Manager',
            skills_desc: 'Find, install, and manage agent capabilities.',
            refresh_btn: 'Refresh',
            repos_title: 'Repository Management',
            repos_desc: 'Configure and sync skill sources.',
            sync_all_btn: 'Sync All',
            add_repo_btn: 'Add Repository',
            table_name: 'Name',
            table_url: 'Source',
            table_stars: 'Stars',
            table_synced: 'Last synced',
            table_actions: 'Actions',
            settings_title: 'Settings',
            settings_desc: 'Configure web interface preferences.',
            setting_theme: 'Theme',
            setting_language: 'Language',
            setting_refresh_interval: 'Auto-Refresh Interval',
            modal_add_repo_title: 'Add Repository',
            modal_repo_label: 'Repository URL or Owner/Repo',
            btn_cancel: 'Cancel',
            btn_add: 'Add',
            modal_install_skill_title: 'Install Skill',
            modal_skill_label: 'Skill Name, URL, or Owner/Repo',
            btn_install: 'Install',
            btn_close: 'Close',
            settings_agents_title: 'Agent Integrations',
            settings_agents_desc: 'Manage which AI agents are enabled for skill installation.',
            search_placeholder: 'Search skills…',
        },
        zh: {
            dashboard: '仪表板',
            skills: '技能管理',
            repos: '仓库管理',
            agents: '智能体',
            settings: '系统设置',
            dashboard_title: '欢迎使用 ASK',
            dashboard_desc: '智能体技能环境概览。',
            installed_skills: '已安装技能',
            configured_repos: '配置仓库',
            synced_repos: '已同步仓库',
            quick_actions: '快捷操作',
            installed_skills_title: '已安装技能',
            skills_title: '技能管理',
            skills_desc: '发现、安装和管理智能体能力。',
            refresh_btn: '刷新',
            repos_title: '仓库管理',
            repos_desc: '配置并同步技能源。',
            sync_all_btn: '同步所有',
            add_repo_btn: '添加仓库',
            table_name: '名称',
            table_url: '来源',
            table_stars: '星标',
            table_synced: '上次同步',
            table_actions: '操作',
            settings_title: '系统设置',
            settings_desc: '配置 Web 界面偏好。',
            setting_theme: '主题',
            setting_language: '语言',
            setting_refresh_interval: '自动刷新间隔',
            modal_add_repo_title: '添加仓库',
            modal_repo_label: '仓库地址 (URL 或 Owner/Repo)',
            btn_cancel: '取消',
            btn_add: '添加',
            modal_install_skill_title: '安装技能',
            modal_skill_label: '技能名称, URL 或 Owner/Repo',
            btn_install: '安装',
            btn_close: '关闭',
            settings_agents_title: '智能体集成',
            settings_agents_desc: '管理启用的 AI 智能体集成。',
            search_placeholder: '搜索技能…',
        },
    };

    // ------------------------------------------------------------------
    // DOM helpers
    // ------------------------------------------------------------------
    const byId = (id) => document.getElementById(id);

    // safeHref only lets http(s) and same-document links through.
    function safeHref(url) {
        try {
            const u = new URL(String(url), window.location.href);
            return (u.protocol === 'https:' || u.protocol === 'http:') ? u.href : '#';
        } catch (_) {
            return '#';
        }
    }

    // h builds an element. Text is always set via textContent and attribute
    // values via setAttribute, so untrusted data can never become markup or
    // script. Event-handler attributes are refused outright.
    function h(tag, props, ...children) {
        const el = document.createElement(tag);
        for (const [key, value] of Object.entries(props || {})) {
            if (value === undefined || value === null || value === false) continue;
            if (/^on/i.test(key)) throw new Error('inline event handlers are not allowed');
            switch (key) {
                case 'class': el.className = value; break;
                case 'text': el.textContent = String(value); break;
                case 'dataset':
                    for (const [k, v] of Object.entries(value)) {
                        if (v !== undefined && v !== null) el.dataset[k] = String(v);
                    }
                    break;
                case 'href': el.setAttribute('href', safeHref(value)); break;
                case 'checked':
                case 'disabled':
                case 'hidden':
                case 'selected':
                    el[key] = Boolean(value);
                    break;
                case 'value': el.value = String(value); break;
                default: el.setAttribute(key, value === true ? '' : String(value));
            }
        }
        appendChildren(el, children);
        return el;
    }

    function appendChildren(el, children) {
        for (const child of children) {
            if (child === undefined || child === null || child === false) continue;
            if (Array.isArray(child)) appendChildren(el, child);
            else if (child instanceof Node) el.appendChild(child);
            else el.appendChild(document.createTextNode(String(child)));
        }
    }

    function setChildren(el, ...children) {
        if (!el) return;
        el.replaceChildren();
        appendChildren(el, children);
    }

    const loader = (label) => h('div', { class: 'loader', role: 'progressbar', 'aria-label': label || 'Loading' });

    function emptyState({ icon, title, text, actions }) {
        return h('div', { class: 'empty-state' },
            icon ? h('div', { class: 'empty-state-icon', 'aria-hidden': 'true', text: icon }) : null,
            h('div', { class: 'empty-state-title', text: title }),
            text ? h('div', { class: 'empty-state-text', text }) : null,
            actions && actions.length ? h('div', { class: 'empty-state-actions' }, actions) : null);
    }

    function button(label, { variant = 'secondary', action, data = {}, aria, title, size } = {}) {
        const classes = ['btn', `btn-${variant}`];
        if (size) classes.push(`btn-${size}`);
        return h('button', {
            type: 'button',
            class: classes.join(' '),
            dataset: Object.assign({ action }, data),
            'aria-label': aria,
            title,
        }, label);
    }

    const capitalize = (s) => (s ? s.charAt(0).toUpperCase() + s.slice(1) : '');

    // ------------------------------------------------------------------
    // API
    // ------------------------------------------------------------------
    class ApiError extends Error {
        constructor(message, { status = 0, detail = '', code = '', data = null } = {}) {
            super(message);
            this.name = 'ApiError';
            this.status = status;
            this.detail = detail || '';
            this.code = code || '';
            // The full JSON error body, for endpoints that return more than
            // a message (e.g. the trust report of a blocked import).
            this.data = data && typeof data === 'object' ? data : null;
        }
    }

    async function api(path, { method = 'GET', body, signal } = {}) {
        const headers = { 'X-Ask-Token': API_TOKEN, Accept: 'application/json' };
        const init = { method, headers, signal, credentials: 'same-origin', cache: 'no-store' };
        if (body !== undefined) {
            headers['Content-Type'] = 'application/json';
            init.body = JSON.stringify(body);
        }
        let res;
        try {
            res = await fetch(path, init);
        } catch (err) {
            if (err && err.name === 'AbortError') throw err;
            setConnection(false);
            throw new ApiError('Cannot reach the ASK server. Is it still running?');
        }
        setConnection(true);

        let data = null;
        if ((res.headers.get('Content-Type') || '').includes('application/json')) {
            try { data = await res.json(); } catch (_) { data = null; }
        }
        if (!res.ok) {
            const message = (data && data.error) || `Request failed (HTTP ${res.status})`;
            throw new ApiError(message, { status: res.status, detail: data && data.detail, code: data && data.code, data });
        }
        return data;
    }

    function setConnection(online) {
        const el = byId('server-status');
        if (!el) return;
        el.classList.toggle('is-offline', !online);
        const text = byId('server-status-text');
        if (text) text.textContent = online ? 'Online' : 'Offline';
    }

    // ------------------------------------------------------------------
    // Toasts
    // ------------------------------------------------------------------
    function toast(message, { type = 'info', detail = '', timeout, action } = {}) {
        const container = byId('toast-container');
        if (!container) return;
        const closeBtn = h('button', { type: 'button', class: 'toast-close', 'aria-label': 'Dismiss notification', title: 'Dismiss' }, '✕');
        const actionBtn = action ? h('button', { type: 'button', class: 'toast-action' }, action.label) : null;
        const el = h('div', { class: `toast ${type}`, role: type === 'error' ? 'alert' : 'status' },
            h('div', { class: 'toast-body' },
                h('div', { class: 'toast-message', text: message }),
                detail ? h('pre', { class: 'toast-detail', text: detail }) : null,
                actionBtn),
            closeBtn);

        let timer = null;
        const dismiss = () => {
            clearTimeout(timer);
            el.classList.add('toast-leaving');
            setTimeout(() => el.remove(), 200);
        };
        const ms = timeout !== undefined ? timeout : (type === 'error' ? 9000 : 3500);
        const arm = () => { if (ms > 0) timer = setTimeout(dismiss, ms); };
        closeBtn.addEventListener('click', dismiss);
        if (actionBtn) actionBtn.addEventListener('click', () => { dismiss(); action.run(); });
        el.addEventListener('mouseenter', () => clearTimeout(timer));
        el.addEventListener('mouseleave', arm);
        container.appendChild(el);
        while (container.children.length > 5) container.firstElementChild.remove();
        arm();
    }

    function toastError(err, fallback) {
        if (err && (err.name === 'AbortError' || err.cancelled)) return;
        const message = (err && err.message) || fallback || 'Something went wrong';
        const opts = { type: 'error', detail: err && err.detail };
        if (err && err.status === 401) {
            opts.action = { label: 'Reload', run: () => window.location.reload() };
        }
        toast(message, opts);
    }

    // ------------------------------------------------------------------
    // Busy state for buttons that trigger long operations
    // ------------------------------------------------------------------
    async function withBusy(btn, busyLabel, fn) {
        if (btn && btn.getAttribute('aria-busy') === 'true') return undefined;
        let saved = null;
        if (btn) {
            saved = Array.from(btn.childNodes);
            btn.disabled = true;
            btn.setAttribute('aria-busy', 'true');
            btn.classList.add('is-busy');
            if (busyLabel) setChildren(btn, h('span', { class: 'btn-spinner', 'aria-hidden': 'true' }), busyLabel);
        }
        state.pending++;
        try {
            return await fn();
        } finally {
            state.pending--;
            if (btn) {
                btn.disabled = false;
                btn.removeAttribute('aria-busy');
                btn.classList.remove('is-busy');
                if (busyLabel && saved) setChildren(btn, saved);
            }
        }
    }

    // Spin the refresh icon inside a button while fn runs.
    async function withSpin(btn, fn) {
        const icon = btn && btn.querySelector('.refresh-icon');
        if (icon) icon.classList.add('spin-anim');
        if (btn) btn.disabled = true;
        try {
            return await fn();
        } finally {
            if (icon) icon.classList.remove('spin-anim');
            if (btn) btn.disabled = false;
        }
    }

    // ------------------------------------------------------------------
    // Modals
    // ------------------------------------------------------------------
    const modalStack = [];
    let confirmResolve = null;

    function openModal(id, focusSelector) {
        const overlay = byId(id);
        if (!overlay || !overlay.hidden) return;
        modalStack.push({ id, returnFocus: document.activeElement });
        overlay.hidden = false;
        overlay.classList.add('active');
        const target = (focusSelector && overlay.querySelector(focusSelector)) ||
            overlay.querySelector('input:not([type="hidden"]):not([disabled]), select, textarea') ||
            overlay.querySelector('.modal-footer .btn-primary:not([disabled]), .modal-footer .btn');
        if (target) target.focus();
    }

    function closeModal(id) {
        const overlay = byId(id);
        if (!overlay || overlay.hidden) return;
        overlay.classList.remove('active');
        overlay.hidden = true;
        const idx = modalStack.findIndex((m) => m.id === id);
        const entry = idx >= 0 ? modalStack.splice(idx, 1)[0] : null;
        if (id === 'confirm-modal' && confirmResolve) {
            const resolve = confirmResolve;
            confirmResolve = null;
            resolve(false);
        }
        if (entry && entry.returnFocus && typeof entry.returnFocus.focus === 'function' && document.contains(entry.returnFocus)) {
            entry.returnFocus.focus();
        }
    }

    const topModal = () => (modalStack.length ? modalStack[modalStack.length - 1].id : null);

    function showConfirm(title, message, { confirmLabel = 'Confirm' } = {}) {
        return new Promise((resolve) => {
            if (confirmResolve) confirmResolve(false);
            byId('confirm-title').textContent = title;
            byId('confirm-message').textContent = message;
            byId('confirm-action-btn').textContent = confirmLabel;
            confirmResolve = resolve;
            openModal('confirm-modal', '#confirm-action-btn');
        });
    }

    function resolveConfirm(result) {
        const resolve = confirmResolve;
        confirmResolve = null;
        closeModal('confirm-modal');
        if (resolve) resolve(result);
    }

    function trapFocus(e) {
        const id = topModal();
        if (!id) return;
        const modal = byId(id);
        const focusables = Array.from(modal.querySelectorAll(
            'button:not([disabled]), [href], input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])'))
            .filter((el) => el.offsetParent !== null);
        if (!focusables.length) return;
        const first = focusables[0];
        const last = focusables[focusables.length - 1];
        if (e.shiftKey && (document.activeElement === first || !modal.contains(document.activeElement))) {
            e.preventDefault();
            last.focus();
        } else if (!e.shiftKey && (document.activeElement === last || !modal.contains(document.activeElement))) {
            e.preventDefault();
            first.focus();
        }
    }

    // ------------------------------------------------------------------
    // Theme & language
    // ------------------------------------------------------------------
    const darkQuery = window.matchMedia ? window.matchMedia('(prefers-color-scheme: light)') : null;

    function applyTheme() {
        let theme = state.settings.theme;
        if (theme !== 'light' && theme !== 'dark') {
            theme = darkQuery && darkQuery.matches ? 'light' : 'dark';
        }
        document.documentElement.setAttribute('data-theme', theme);
    }

    function changeTheme(theme) {
        state.settings.theme = ['light', 'dark', 'system'].includes(theme) ? theme : 'system';
        prefs.set('ask-theme', state.settings.theme);
        applyTheme();
    }

    function changeLanguage(lang) {
        state.settings.language = lang === 'zh' ? 'zh' : 'en';
        prefs.set('ask-lang', state.settings.language);
        updateTranslations();
    }

    function updateTranslations() {
        const t = translations[state.settings.language] || translations.en;
        document.documentElement.lang = state.settings.language === 'zh' ? 'zh-CN' : 'en';
        document.querySelectorAll('[data-i18n]').forEach((el) => {
            const key = el.dataset.i18n;
            if (t[key]) el.textContent = t[key];
        });
        const search = byId('skill-search');
        if (search) search.placeholder = t.search_placeholder;
    }

    function syncSettingsControls() {
        const theme = byId('theme-select');
        if (theme) theme.value = state.settings.theme;
        const lang = byId('lang-select');
        if (lang) lang.value = state.settings.language;
        const refresh = byId('refresh-interval-select');
        if (refresh) refresh.value = String(state.settings.refreshInterval);
    }

    // ------------------------------------------------------------------
    // Navigation
    // ------------------------------------------------------------------
    function showView(view) {
        if (!VIEWS.includes(view)) view = 'dashboard';
        state.view = view;
        prefs.set('ask-current-view', view);
        document.querySelectorAll('.nav-item').forEach((el) => {
            const active = el.dataset.view === view;
            el.classList.toggle('active', active);
            if (active) el.setAttribute('aria-current', 'page');
            else el.removeAttribute('aria-current');
        });
        document.querySelectorAll('.view-section').forEach((el) => {
            el.hidden = el.id !== `view-${view}`;
        });
    }

    function navigate(view) {
        showView(view);
        switch (state.view) {
            case 'dashboard': loadDashboard(); break;
            case 'skills':
                applyViewMode();
                if (state.skillTab === 'available') runSearch();
                else loadSkills();
                break;
            case 'repos': loadRepos(); break;
            case 'agents': loadConfig().then(renderAgents); break;
            case 'settings': loadConfig(); syncSettingsControls(); break;
            default: break;
        }
    }

    // ------------------------------------------------------------------
    // Config
    // ------------------------------------------------------------------
    async function loadConfig({ silent = false } = {}) {
        try {
            state.config = await api('/api/config');
            const version = state.config.version ? `v${state.config.version}` : '';
            byId('server-version').textContent = version;
            byId('system-version').textContent = version || 'unknown';
            const rootInput = byId('system-project-root');
            if (rootInput && document.activeElement !== rootInput) rootInput.value = state.config.project_root_display || state.config.project_root || '';
        } catch (err) {
            if (!silent) toastError(err, 'Failed to load configuration');
        }
        return state.config;
    }

    const enabledTargets = () => ((state.config && state.config.tool_targets) || []).filter((t) => t.enabled);
    const supportedAgents = () => new Set((state.config && state.config.agents) || []);

    // Human-readable agent names ("copilot" -> "GitHub Copilot"), from the
    // server so the CLI and the UI agree.
    function agentLabel(name) {
        const names = (state.config && state.config.display_names) || {};
        return names[name] || capitalize(name);
    }

    // The shared project store (.agent/skills) holds every installed skill;
    // it is not an agent, so it is left out of per-skill agent lists.
    function isStoreTarget(name) {
        return name === ((state.config && state.config.store_target) || 'agent');
    }

    const skillAgents = (skill) => (skill.agents || []).filter((a) => !isStoreTarget(a));

    // Skills directories are shown as configured; a bare relative path such
    // as Clawdbot's "skills" gets a "./" so it reads as a project path.
    function displayDir(dir) {
        const d = String(dir || '');
        if (!d || /^(?:[.~/\\]|[a-z]:)/i.test(d)) return d;
        return `./${d}`;
    }

    async function saveProjectRoot(form) {
        const input = byId('system-project-root');
        const dir = input.value.trim();
        if (!dir) {
            toast('Enter a project directory', { type: 'error' });
            input.focus();
            return;
        }
        await withBusy(form.querySelector('button[type="submit"]'), 'Saving…', async () => {
            try {
                const res = await api('/api/config/update', { method: 'POST', body: { project_root: dir } });
                if (res && (res.project_root_display || res.project_root)) input.value = res.project_root_display || res.project_root;
                toast('Project root updated', { type: 'success' });
                state.skillsLoaded = false;
                await Promise.all([loadConfig(), loadStats({ silent: true }), loadRepos({ silent: true })]);
            } catch (err) {
                toastError(err, 'Failed to update project root');
            }
        });
    }

    // ------------------------------------------------------------------
    // Agents
    // ------------------------------------------------------------------
    function renderAgents() {
        const container = byId('agent-settings-list');
        if (!container) return;
        const agents = (state.config && state.config.agent_targets) || null;
        if (!agents) {
            setChildren(container, loader('Loading agents'));
            return;
        }
        if (!agents.length) {
            setChildren(container, emptyState({ icon: '🤖', title: 'No agents available' }));
            return;
        }
        // The path is shown below the name; don't repeat it in the label.
        const labelOf = (agent) => String(agent.display_name || agentLabel(agent.name)).replace(` (${agent.skills_dir})`, '');
        // The project store first, then agents by name.
        const sorted = agents.slice().sort((a, b) => (isStoreTarget(b.name) - isStoreTarget(a.name))
            || labelOf(a).localeCompare(labelOf(b), undefined, { sensitivity: 'base' }));
        setChildren(container, sorted.map((agent) => {
            const id = `agent-toggle-${agent.name.replace(/[^a-z0-9_-]/gi, '_')}`;
            const label = labelOf(agent);
            return h('div', { class: `agent-item${agent.enabled ? ' is-enabled' : ''}` },
                h('div', { class: 'agent-info' },
                    h('label', { class: 'agent-name', for: id, text: label }),
                    h('span', { class: 'agent-path', text: displayDir(agent.skills_dir) }),
                    agent.shared_with && agent.shared_with.length
                        ? h('span', { class: 'agent-note', text: `Also used by ${agent.shared_with.join(', ')}` })
                        : null),
                h('label', { class: 'switch' },
                    h('input', {
                        type: 'checkbox',
                        id,
                        role: 'switch',
                        checked: agent.enabled,
                        dataset: { change: 'agent-toggle', agent: agent.name },
                        'aria-label': `Enable ${label}`,
                    }),
                    h('span', { class: 'slider', 'aria-hidden': 'true' })));
        }));
    }

    async function toggleAgent(input) {
        const name = input.dataset.agent;
        const enabled = input.checked;
        input.disabled = true;
        state.pending++;
        try {
            await api('/api/config/update', { method: 'POST', body: { agent: name, enabled } });
            toast(`${agentLabel(name)} ${enabled ? 'enabled' : 'disabled'}`, { type: 'success' });
            state.skillsLoaded = false;
            await loadConfig();
        } catch (err) {
            input.checked = !enabled;
            toastError(err, 'Failed to update agent');
        } finally {
            state.pending--;
            input.disabled = false;
            renderAgents();
        }
    }

    // ------------------------------------------------------------------
    // Dashboard
    // ------------------------------------------------------------------
    async function loadStats({ silent = false } = {}) {
        try {
            state.stats = await api('/api/stats');
        } catch (err) {
            if (!silent) toastError(err, 'Failed to load statistics');
        }
        renderStats();
    }

    function renderStats() {
        const s = state.stats || {};
        const fmt = (v) => (typeof v === 'number' ? v.toLocaleString() : '-');
        byId('stat-skills').textContent = fmt(s.installed_skills);
        byId('stat-repos').textContent = fmt(s.configured_repos);
        byId('stat-synced').textContent = fmt(s.synced_repos);
    }

    async function loadDashboard({ silent = false } = {}) {
        if (!state.skillsLoaded) setChildren(byId('recent-skills-list'), h('div', { class: 'empty-state-inline', text: 'Loading…' }));
        await Promise.all([loadStats({ silent }), fetchSkills({ silent })]);
        renderRecentSkills();
    }

    function renderRecentSkills() {
        const container = byId('recent-skills-list');
        if (!container) return;
        const skills = state.skills || [];
        if (!skills.length) {
            setChildren(container, h('div', { class: 'empty-state-inline' },
                'No skills installed yet. ',
                h('button', { type: 'button', class: 'link-button', dataset: { action: 'browse-skills' } }, 'Browse available skills')));
            return;
        }
        setChildren(container, skills.slice(0, 6).map((skill) => h('button', {
            type: 'button',
            class: 'recent-skill-card',
            dataset: { action: 'skill-info', name: skill.name },
            'aria-label': `Show details for ${skill.name}`,
        },
        skillIcon(skill, 'recent-skill-icon'),
        h('span', { class: 'recent-skill-text' },
            h('span', { class: 'recent-skill-name', text: skill.name }),
            h('span', { class: 'recent-skill-agents', text: skillAgents(skill).length ? skillAgents(skill).map(agentLabel).join(', ') : 'Project only' })))));
    }

    async function refreshDashboard(btn) {
        await withSpin(btn, () => Promise.all([loadDashboard(), loadConfig({ silent: true })]));
    }

    // ------------------------------------------------------------------
    // Skills: installed
    // ------------------------------------------------------------------
    async function fetchSkills({ silent = false } = {}) {
        try {
            const skills = await api('/api/skills');
            state.skills = Array.isArray(skills) ? skills : [];
            state.skillsLoaded = true;
        } catch (err) {
            if (!silent) toastError(err, 'Failed to load skills');
        }
        return state.skills;
    }

    async function loadSkills({ silent = false } = {}) {
        const list = byId('skills-list');
        if (!state.skillsLoaded) {
            setChildren(list, loader('Loading skills'));
            list.setAttribute('aria-busy', 'true');
        }
        await Promise.all([fetchSkills({ silent }), state.repos.length ? null : loadRepoNames()]);
        list.setAttribute('aria-busy', 'false');
        renderFilters();
        if (state.view === 'skills' && state.skillTab === 'installed') renderInstalled();
    }

    async function loadRepoNames() {
        try {
            const repos = await api('/api/repos');
            state.repos = Array.isArray(repos) ? repos : [];
        } catch (_) { /* filters simply omit configured repos */ }
    }

    function renderFilters() {
        const agentSelect = byId('filter-agent');
        const repoSelect = byId('filter-repo');
        const agents = new Set();
        const repos = new Set(state.repos.map((r) => r.name));
        state.skills.forEach((s) => {
            skillAgents(s).forEach((a) => agents.add(a));
            if (s.repo) repos.add(s.repo);
        });

        const fill = (select, values, allLabel, labelFn) => {
            const current = select.value;
            setChildren(select, h('option', { value: '' }, allLabel),
                Array.from(values).sort().map((v) => h('option', { value: v }, labelFn ? labelFn(v) : v)));
            select.value = values.has(current) ? current : '';
        };
        fill(agentSelect, agents, 'All Agents', agentLabel);
        fill(repoSelect, repos, 'All Repos');
        agentSelect.hidden = state.skillTab !== 'installed' || agents.size === 0;
        repoSelect.hidden = repos.size === 0;
    }

    function renderInstalled() {
        const agent = byId('filter-agent').value;
        const repo = byId('filter-repo').value;
        const q = state.query.toLowerCase();
        setNotice('');
        let skills = state.skills;
        if (agent) skills = skills.filter((s) => (s.agents || []).includes(agent));
        if (repo) skills = skills.filter((s) => s.repo === repo);
        if (q) {
            skills = skills.filter((s) => s.name.toLowerCase().includes(q) ||
                (s.description || '').toLowerCase().includes(q));
        }

        const list = byId('skills-list');
        if (!skills.length) {
            if (!state.skills.length) {
                setChildren(list, emptyState({
                    icon: '📦',
                    title: 'No skills installed',
                    text: 'Browse the skills available in your configured repositories and install one to get started.',
                    actions: [button('Browse skills', { variant: 'primary', action: 'browse-skills' })],
                }));
            } else {
                setChildren(list, emptyState({
                    icon: '🔍',
                    title: 'No matching skills',
                    text: 'No installed skill matches your search or filters.',
                    actions: [button('Clear filters', { action: 'clear-filters' })],
                }));
            }
            return;
        }
        setChildren(list, skills.map(installedSkillCard));
    }

    function badge(text, kind) {
        return h('span', { class: `skill-version${kind ? ` badge-${kind}` : ''}`, text });
    }

    function installedSkillCard(skill) {
        return h('article', { class: 'skill-card' },
            h('div', { class: 'skill-header' },
                h('div', { class: 'skill-title-group' },
                    skillIcon(skill, 'skill-icon'),
                    h('div', { class: 'skill-heading' },
                        h('h3', { class: 'skill-name', text: skill.name }),
                        h('div', { class: 'skill-meta' },
                            skill.repo ? badge(skill.repo, 'repo') : null,
                            skillAgents(skill).map((a) => badge(agentLabel(a), 'agent')),
                            skill.version ? badge(`v${skill.version}`) : null)))),
            h('p', { class: 'skill-description', text: skill.description || 'No description available.' }),
            h('div', { class: 'skill-actions' },
                button('Info', { action: 'skill-info', data: { name: skill.name }, aria: `Show details for ${skill.name}` }),
                button('Uninstall', { variant: 'quiet-danger', action: 'uninstall', data: { name: skill.name }, aria: `Uninstall ${skill.name}` })));
    }

    async function uninstallSkill(name, btn) {
        const ok = await showConfirm('Uninstall skill',
            `Uninstall "${name}" from every agent in this project? The skill files will be removed.`,
            { confirmLabel: 'Uninstall' });
        if (!ok) return;
        await withBusy(btn, 'Uninstalling…', async () => {
            try {
                await api('/api/skills/uninstall', { method: 'POST', body: { name } });
                toast(`Uninstalled ${name}`, { type: 'success' });
                if (state.detailSkill === name) closeModal('skill-detail-modal');
                await refreshAfterSkillChange();
            } catch (err) {
                toastError(err, 'Uninstall failed');
            }
        });
    }

    async function refreshAfterSkillChange() {
        await Promise.all([fetchSkills({ silent: true }), loadStats({ silent: true })]);
        renderFilters();
        if (state.view === 'skills') {
            if (state.skillTab === 'installed') renderInstalled();
            else runSearch();
        } else if (state.view === 'dashboard') {
            renderRecentSkills();
        }
    }

    // ------------------------------------------------------------------
    // Skills: available (search)
    // ------------------------------------------------------------------
    function switchSkillTab(tab) {
        state.skillTab = tab === 'available' ? 'available' : 'installed';
        document.querySelectorAll('.tab-btn[data-tab]').forEach((b) => {
            const active = b.dataset.tab === state.skillTab;
            b.classList.toggle('active', active);
            b.setAttribute('aria-selected', String(active));
        });
        renderFilters();
        if (state.skillTab === 'installed') {
            if (state.searchController) state.searchController.abort();
            loadSkills();
        } else {
            runSearch();
        }
    }

    function setNotice(text, kind) {
        const el = byId('search-notice');
        if (!el) return;
        el.textContent = text || '';
        el.className = `search-notice${kind ? ` is-${kind}` : ''}`;
        el.hidden = !text;
    }

    async function runSearch() {
        clearTimeout(state.searchTimer);
        if (state.searchController) state.searchController.abort();
        const controller = new AbortController();
        state.searchController = controller;

        const list = byId('skills-list');
        setChildren(list, loader('Searching'));
        list.setAttribute('aria-busy', 'true');
        setNotice('');

        const params = new URLSearchParams({ q: state.query });
        const repo = byId('filter-repo').value;
        if (repo) params.set('repo', repo);

        try {
            if (!state.skillsLoaded) await fetchSkills({ silent: true });
            const data = await api(`/api/skills/search?${params}`, { signal: controller.signal });
            if (controller !== state.searchController) return;
            renderSearchResults(data || { results: [] });
        } catch (err) {
            if (err && err.name === 'AbortError') return;
            setChildren(list, emptyState({
                icon: '⚠️',
                title: 'Search failed',
                text: err.message,
                actions: [button('Try again', { action: 'refresh-skills' })],
            }));
        } finally {
            if (controller === state.searchController) list.setAttribute('aria-busy', 'false');
        }
    }

    function scheduleSearch() {
        clearTimeout(state.searchTimer);
        state.searchTimer = setTimeout(runSearch, SEARCH_DEBOUNCE_MS);
    }

    function renderSearchResults(data) {
        const list = byId('skills-list');
        const results = Array.isArray(data.results) ? data.results : [];
        const warnings = Array.isArray(data.warnings) ? data.warnings : [];

        let notice = '';
        if (results.length) {
            notice = data.source === 'local'
                ? `${results.length} skill${results.length === 1 ? '' : 's'} from synced repositories`
                : `${results.length} result${results.length === 1 ? '' : 's'} from a live search of your sources`;
        }
        if (warnings.length) notice += `${notice ? ' · ' : ''}Some sources could not be searched: ${warnings.join('; ')}`;
        setNotice(notice, warnings.length ? 'warning' : '');

        if (!results.length) {
            const actions = [];
            if (state.query) actions.push(button('Clear search', { action: 'clear-search' }));
            actions.push(button('Sync repositories', { variant: state.query ? 'secondary' : 'primary', action: 'sync-all' }));
            setChildren(list, emptyState({
                icon: '🔍',
                title: 'No skills found',
                text: state.query
                    ? `Nothing matches "${state.query}". Try another keyword, or sync your repositories to refresh the local index.`
                    : 'Sync your repositories to browse the skills they provide.',
                actions,
            }));
            return;
        }

        const installed = new Set(state.skills.map((s) => s.name));
        setChildren(list, results.map((item) => {
            const isInstalled = installed.has(item.name);
            const viewUrl = item.url && /^https:\/\//i.test(item.url) ? item.url : '';
            return h('article', { class: 'skill-card' },
                h('div', { class: 'skill-header' },
                    h('div', { class: 'skill-title-group' },
                        skillIcon(item, 'skill-icon'),
                        h('div', { class: 'skill-heading' },
                            h('h3', { class: 'skill-name', text: item.name }),
                            h('div', { class: 'skill-meta' },
                                item.repo ? badge(item.repo, 'repo') : null,
                                item.stars ? h('span', { class: 'stars', 'aria-label': `${item.stars} stars` }, `★ ${Number(item.stars).toLocaleString()}`) : null)))),
                h('p', { class: 'skill-description', text: item.description || 'No description available.' }),
                h('div', { class: 'skill-actions' },
                    isInstalled
                        ? h('button', { type: 'button', class: 'btn btn-secondary', disabled: true }, '✓ Installed')
                        : button('Install', { variant: 'primary', action: 'install', data: { ref: item.install || item.full_name || item.name }, aria: `Install ${item.name}` }),
                    viewUrl ? h('a', { class: 'btn btn-secondary', href: viewUrl, target: '_blank', rel: 'noopener noreferrer', 'aria-label': `View ${item.name} on GitHub` }, 'View ↗') : null));
        }));
    }

    function clearSearch() {
        const input = byId('skill-search');
        input.value = '';
        state.query = '';
        byId('search-clear').hidden = true;
        if (state.skillTab === 'available') runSearch();
        else renderInstalled();
        input.focus();
    }

    function clearFilters() {
        byId('filter-agent').value = '';
        byId('filter-repo').value = '';
        clearSearch();
    }

    async function viewRepoSkills(repoName) {
        showView('skills');
        applyViewMode();
        if (!state.skillsLoaded) await fetchSkills({ silent: true });
        state.skillTab = 'available';
        document.querySelectorAll('.tab-btn[data-tab]').forEach((b) => {
            const active = b.dataset.tab === 'available';
            b.classList.toggle('active', active);
            b.setAttribute('aria-selected', String(active));
        });
        renderFilters();
        byId('filter-repo').value = repoName;
        byId('skill-search').value = '';
        state.query = '';
        byId('search-clear').hidden = true;
        runSearch();
    }

    function applyViewMode() {
        const list = byId('skills-list');
        list.classList.toggle('list-view', state.viewMode === 'list');
        ['grid', 'list'].forEach((mode) => {
            const btn = byId(`view-${mode}`);
            const active = state.viewMode === mode;
            btn.classList.toggle('active', active);
            btn.setAttribute('aria-pressed', String(active));
        });
    }

    function setViewMode(mode) {
        state.viewMode = mode === 'list' ? 'list' : 'grid';
        prefs.set('ask-view-mode', state.viewMode);
        applyViewMode();
    }

    async function refreshSkills(btn) {
        await withSpin(btn, async () => {
            if (state.skillTab === 'available') await runSearch();
            else {
                state.skillsLoaded = false;
                await loadSkills();
            }
        });
    }

    // ------------------------------------------------------------------
    // Install
    // ------------------------------------------------------------------
    async function openInstallModal(ref) {
        if (!state.config) await loadConfig();
        byId('install-skill-name').value = ref || '';
        const select = byId('install-skill-agent');
        const supported = supportedAgents();
        setChildren(select,
            h('option', { value: '' }, 'All enabled agents'),
            enabledTargets()
                .filter((t) => supported.has(t.name))
                .map((t) => h('option', { value: t.name }, `${agentLabel(t.name)} (${displayDir(t.skills_dir)})`)));
        openModal('install-skill-modal', ref ? 'button[type="submit"]' : '#install-skill-name');
    }

    // installSkill posts an install request. Skills that were resolved through
    // a remote registry (SkillHub) need explicit consent before ASK installs
    // them, so the server answers 409 "confirmation_required" and we ask.
    async function installSkill(body) {
        try {
            return await api('/api/skills/install', { method: 'POST', body });
        } catch (err) {
            if (!(err instanceof ApiError) || err.code !== 'confirmation_required') throw err;
            const ok = await showConfirm('Install from SkillHub?',
                `${err.detail || err.message}\n\nOnly continue if you trust this source.`,
                { confirmLabel: 'Install' });
            if (!ok) {
                const cancelled = new ApiError('Installation cancelled');
                cancelled.cancelled = true;
                throw cancelled;
            }
            return api('/api/skills/install', { method: 'POST', body: { ...body, confirm: true } });
        }
    }

    async function performInstall(form) {
        const name = byId('install-skill-name').value.trim();
        const agent = byId('install-skill-agent').value;
        if (!name) {
            toast('Enter a skill name, URL or owner/repo', { type: 'error' });
            return;
        }
        await withBusy(form.querySelector('button[type="submit"]'), 'Installing…', async () => {
            try {
                const body = { name };
                if (agent) body.agent = agent;
                await installSkill(body);
                closeModal('install-skill-modal');
                toast(`Installed ${name}`, { type: 'success' });
                await refreshAfterSkillChange();
            } catch (err) {
                toastError(err, 'Installation failed');
            }
        });
    }

    // ------------------------------------------------------------------
    // Repositories
    // ------------------------------------------------------------------
    async function loadRepos({ silent = false } = {}) {
        const tbody = byId('repos-list').querySelector('tbody');
        if (!state.repos.length) {
            setChildren(tbody, h('tr', {}, h('td', { colspan: '5' }, loader('Loading repositories'))));
        }
        try {
            const repos = await api('/api/repos');
            state.repos = Array.isArray(repos) ? repos : [];
            renderRepos();
        } catch (err) {
            if (!silent) toastError(err, 'Failed to load repositories');
            if (!state.repos.length) {
                setChildren(tbody, h('tr', {}, h('td', { colspan: '5' }, emptyState({
                    icon: '⚠️',
                    title: 'Could not load repositories',
                    text: err.message,
                    actions: [button('Try again', { action: 'refresh-repos' })],
                }))));
            }
        }
    }

    function renderRepos() {
        const tbody = byId('repos-list').querySelector('tbody');
        if (!state.repos.length) {
            setChildren(tbody, h('tr', {}, h('td', { colspan: '5' }, emptyState({
                icon: '📁',
                title: 'No repositories',
                text: 'Add a GitHub repository to browse and install its skills.',
                actions: [button('Add repository', { variant: 'primary', action: 'open-add-repo' })],
            }))));
            return;
        }
        setChildren(tbody, state.repos.map((repo) => {
            const isLink = /^https:\/\//i.test(repo.url || '');
            const kind = REPO_KINDS[repo.type] || (repo.type ? { label: capitalize(repo.type), hint: '' } : null);
            const synced = repo.last_synced ? new Date(repo.last_synced) : null;
            const syncedOk = synced && !Number.isNaN(synced.getTime());
            // Only folder repositories are cloned; registries and searches
            // are queried live, so they have nothing to sync.
            const live = repo.type && repo.type !== 'dir';
            const liveHint = repo.type === 'topic' ? 'Searches are queried live' : 'Registries are queried live';
            let syncCell;
            if (live) {
                syncCell = h('td', { class: 'sync-cell muted', title: liveHint },
                    h('span', { 'aria-hidden': 'true', text: '—' }), h('span', { class: 'sr-only', text: liveHint }));
            } else {
                syncCell = h('td', { class: syncedOk ? 'sync-cell' : 'sync-cell muted', title: syncedOk ? synced.toLocaleString() : 'Not synced yet. Sync to browse its skills offline.' },
                    syncedOk ? relativeTime(synced) : 'Never');
            }
            return h('tr', {},
                h('td', {},
                    h('div', { class: 'repo-name-cell' },
                        skillIcon({ name: repo.name, url: repo.url }, 'repo-icon'),
                        h('strong', { text: repo.name }),
                        kind ? h('span', { class: 'repo-type', title: kind.hint || null, text: kind.label }) : null)),
                h('td', { class: 'url-cell' },
                    isLink
                        ? h('a', { href: repo.url, target: '_blank', rel: 'noopener noreferrer', class: 'repo-link', title: repo.url }, displayRepoURL(repo.url))
                        : h('span', { class: 'mono muted', title: repo.url, text: repo.url })),
                h('td', { class: 'num-col', text: repo.stars ? Number(repo.stars).toLocaleString() : '–' }),
                syncCell,
                h('td', { class: 'actions-col' },
                    h('div', { class: 'repo-actions' },
                        live
                            ? iconButton('refresh', `No sync needed for ${repo.name}: ${liveHint.toLowerCase()}`, { disabled: true })
                            : iconButton('refresh', `Sync ${repo.name}`, { action: 'sync-repo', data: { name: repo.name } }),
                        iconButton('list', `Browse skills in ${repo.name}`, { action: 'repo-skills', data: { name: repo.name } }),
                        iconButton('trash', `Remove ${repo.name}`, { action: 'remove-repo', data: { name: repo.name }, danger: true }))));
        }));
    }

    // Human labels for repository types (the config keeps the short names).
    const REPO_KINDS = {
        dir: { label: 'Folder', hint: 'A GitHub folder; every subfolder with a SKILL.md is a skill' },
        registry: { label: 'Registry', hint: 'A curated index of skills from many repositories' },
        topic: { label: 'Search', hint: 'A GitHub search for repositories by topic' },
        skillhub: { label: 'SkillHub', hint: 'Skills from the SkillHub registry' },
    };

    // github.com URLs are shown without the scheme and the default-branch
    // segment: https://github.com/a/b/tree/HEAD/skills -> github.com/a/b/skills.
    function displayRepoURL(url) {
        return String(url || '')
            .replace(/^https:\/\//i, '')
            .replace(/^(github\.com\/[^/]+\/[^/]+)\/(?:tree|blob)\/HEAD(?=\/)/i, '$1');
    }

    const RELATIVE_UNITS = [
        ['year', 365 * 24 * 3600], ['month', 30 * 24 * 3600], ['week', 7 * 24 * 3600],
        ['day', 24 * 3600], ['hour', 3600], ['minute', 60],
    ];

    function relativeTime(date) {
        const zh = state.settings.language === 'zh';
        const justNow = zh ? '刚刚' : 'Just now';
        const seconds = (date.getTime() - Date.now()) / 1000;
        if (Math.abs(seconds) < 60) return justNow;
        const rtf = new Intl.RelativeTimeFormat(zh ? 'zh' : 'en', { numeric: 'auto' });
        for (const [unit, size] of RELATIVE_UNITS) {
            if (Math.abs(seconds) >= size) {
                const text = rtf.format(Math.round(seconds / size), unit);
                return text.charAt(0).toUpperCase() + text.slice(1);
            }
        }
        return justNow;
    }

    // Minimal line icons, built node by node with DOM APIs (CSP-safe).
    const ICON_PATHS = {
        refresh: ['M23 4v6h-6', 'M1 20v-6h6', 'M3.51 9a9 9 0 0 1 14.85-3.36L23 10', 'M1 14l4.64 4.36A9 9 0 0 0 20.49 15'],
        list: ['M8 6h13', 'M8 12h13', 'M8 18h13', 'M3 6h.01', 'M3 12h.01', 'M3 18h.01'],
        trash: ['M3 6h18', 'M19 6l-1 14a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2L5 6', 'M10 11v6', 'M14 11v6', 'M9 6V4a1 1 0 0 1 1-1h4a1 1 0 0 1 1 1v2'],
    };

    function svgIcon(name) {
        const NS = 'http://www.w3.org/2000/svg';
        const svg = document.createElementNS(NS, 'svg');
        for (const [k, v] of Object.entries({
            viewBox: '0 0 24 24', width: '16', height: '16', fill: 'none', stroke: 'currentColor',
            'stroke-width': '2', 'stroke-linecap': 'round', 'stroke-linejoin': 'round', 'aria-hidden': 'true', focusable: 'false',
        })) svg.setAttribute(k, v);
        svg.setAttribute('class', 'icon');
        for (const d of ICON_PATHS[name] || []) {
            const path = document.createElementNS(NS, 'path');
            path.setAttribute('d', d);
            svg.appendChild(path);
        }
        return svg;
    }

    function iconButton(icon, label, { action, data = {}, danger = false, disabled = false } = {}) {
        return h('button', {
            type: 'button',
            class: `btn-icon icon-action${danger ? ' is-danger' : ''}`,
            dataset: action ? Object.assign({ action }, data) : data,
            // aria-disabled (not disabled) keeps the tooltip and focus.
            'aria-disabled': disabled ? 'true' : null,
            'aria-label': label,
            title: label,
        }, svgIcon(icon));
    }

    async function addRepo(form) {
        const input = byId('repo-url');
        const url = input.value.trim();
        if (!url) {
            toast('Enter a repository URL or owner/repo', { type: 'error' });
            input.focus();
            return;
        }
        await withBusy(form.querySelector('button[type="submit"]'), 'Adding…', async () => {
            try {
                await api('/api/repos/add', { method: 'POST', body: { url, sync: true } });
                closeModal('add-repo-modal');
                input.value = '';
                toast(`Added ${url}`, { type: 'success' });
                await Promise.all([loadRepos({ silent: true }), loadStats({ silent: true })]);
            } catch (err) {
                toastError(err, 'Failed to add repository');
            }
        });
    }

    async function removeRepo(name, btn) {
        const ok = await showConfirm('Remove repository',
            `Remove "${name}" from the configured repositories? Installed skills are not affected.`,
            { confirmLabel: 'Remove' });
        if (!ok) return;
        await withBusy(btn, 'Removing…', async () => {
            try {
                await api('/api/repos/remove', { method: 'POST', body: { name } });
                toast(`Removed ${name}`, { type: 'success' });
                await Promise.all([loadRepos({ silent: true }), loadStats({ silent: true })]);
            } catch (err) {
                toastError(err, 'Failed to remove repository');
            }
        });
    }

    async function syncRepo(name, btn) {
        const label = name || 'all repositories';
        const iconOnly = btn && btn.classList.contains('icon-action');
        const icon = iconOnly ? btn.querySelector('.icon') : null;
        if (icon) icon.classList.add('spin-anim');
        await withBusy(btn, iconOnly ? '' : 'Syncing…', async () => {
            toast(`Syncing ${label}…`, { type: 'info', timeout: 2500 });
            try {
                await api('/api/repos/sync', { method: 'POST', body: name ? { name } : {} });
                toast(name ? `${name} synced` : 'All repositories synced', { type: 'success' });
                await Promise.all([loadRepos({ silent: true }), loadStats({ silent: true })]);
                if (state.view === 'skills' && state.skillTab === 'available') runSearch();
            } catch (err) {
                toastError(err, 'Sync failed');
            } finally {
                if (icon) icon.classList.remove('spin-anim');
            }
        });
    }

    // ------------------------------------------------------------------
    // Scan & import
    // ------------------------------------------------------------------
    function openScanModal() {
        byId('scan-results-area').hidden = true;
        setChildren(byId('scan-results-list'));
        byId('btn-import-selected').disabled = true;
        state.scanned = [];
        openModal('scan-skill-modal', '#scan-path');
    }

    async function performScan(form) {
        const path = byId('scan-path').value.trim();
        if (!path) {
            toast('Enter a directory to scan', { type: 'error' });
            return;
        }
        const list = byId('scan-results-list');
        byId('scan-results-area').hidden = false;
        setChildren(list, loader('Scanning'));
        byId('btn-import-selected').disabled = true;
        await withBusy(form.querySelector('button[type="submit"]'), 'Scanning…', async () => {
            try {
                const results = await api('/api/skills/scan', { method: 'POST', body: { path } });
                state.scanned = Array.isArray(results) ? results : [];
                renderScanResults();
            } catch (err) {
                state.scanned = [];
                setChildren(list, h('div', { class: 'scan-empty is-error', text: err.message }));
            }
        });
    }

    function renderScanResults() {
        const list = byId('scan-results-list');
        if (!state.scanned.length) {
            setChildren(list, h('div', { class: 'scan-empty', text: 'No skills found. A skill is a folder containing SKILL.md.' }));
            return;
        }
        setChildren(list, state.scanned.map((item, idx) => {
            const meta = item.meta || {};
            const name = meta.name || String(item.path || '').split(/[/\\]/).filter(Boolean).pop() || 'skill';
            const id = `scan-item-${idx}`;
            return h('label', { class: 'scan-result-item', for: id, id: `scan-row-${idx}` },
                h('input', { type: 'checkbox', id, class: 'scan-check', dataset: { idx, change: 'scan-check' } }),
                h('span', { class: 'scan-result-info' },
                    h('span', { class: 'scan-result-name', text: name }),
                    h('span', { class: 'scan-result-path', text: item.path }),
                    h('span', { class: 'scan-result-desc', text: meta.description || 'No description' }),
                    h('span', { class: 'scan-result-note', id: `scan-note-${idx}`, hidden: true })),
                h('span', { class: 'scan-result-status', id: `scan-status-${idx}`, role: 'status', hidden: true }));
        }));
    }

    function updateImportButton() {
        byId('btn-import-selected').disabled = !document.querySelector('.scan-check:checked');
    }

    function selectAllScanResults() {
        const checks = Array.from(document.querySelectorAll('.scan-check:not(:disabled)'));
        const allChecked = checks.length && checks.every((c) => c.checked);
        checks.forEach((c) => { c.checked = !allChecked; });
        updateImportButton();
    }

    // How a failed import is shown: a short badge for the result row, a
    // toast type, and an optional note (e.g. the trust-gate blockers).
    function describeImportFailure(err) {
        const data = (err && err.data) || {};
        switch (err && err.code) {
            case 'already_installed':
                return { kind: 'warning', badge: 'Already installed' };
            case 'conflict':
                return { kind: 'warning', badge: 'Name in use', note: err.detail };
            case 'trust_blocked': {
                const blockers = Array.isArray(data.blockers) ? data.blockers : [];
                const lines = blockers.map((b) => `• ${b}`);
                if (data.more_blockers > 0) lines.push(`• and ${data.more_blockers} more`);
                return {
                    kind: 'error',
                    badge: data.grade ? `Blocked · Grade ${data.grade}` : 'Blocked',
                    note: lines.length ? lines.join('\n') : err.detail,
                };
            }
            case 'not_a_skill':
                return { kind: 'error', badge: 'Not a skill', note: err.detail };
            case 'policy_blocked':
                return { kind: 'error', badge: 'Not allowed', note: err.detail };
            default:
                return { kind: 'error', badge: 'Failed', note: err && (err.detail || err.message) };
        }
    }

    function setScanStatus(idx, kind, badge, note) {
        const status = byId(`scan-status-${idx}`);
        if (status) {
            status.className = `scan-result-status is-${kind}`;
            status.textContent = badge;
            status.hidden = !badge;
        }
        const noteEl = byId(`scan-note-${idx}`);
        if (noteEl) {
            noteEl.className = `scan-result-note is-${kind}`;
            noteEl.textContent = note || '';
            noteEl.hidden = !note;
        }
    }

    // Imports run one at a time through `ask skill install`, so each skill
    // gets the trust check, an ask.lock entry and the usual conflict checks.
    async function importSelectedSkills(btn) {
        const checks = Array.from(document.querySelectorAll('.scan-check:checked'));
        if (!checks.length) return;
        const modal = byId('scan-skill-modal');
        const controls = Array.from(modal.querySelectorAll('.scan-check, #scan-path, #scan-btn, [data-action="scan-select-all"]'));
        const wasDisabled = new Map(controls.map((c) => [c, c.disabled]));
        controls.forEach((c) => { c.disabled = true; });

        const imported = [];
        const failed = [];
        try {
            await withBusy(btn, 'Importing…', async () => {
                for (const check of checks) {
                    const idx = parseInt(check.dataset.idx, 10);
                    const item = state.scanned[idx];
                    if (!item) continue;
                    setScanStatus(idx, 'working', 'Importing…');
                    try {
                        const res = await api('/api/skills/import', { method: 'POST', body: { src_path: item.path } });
                        const name = (res && res.name) || item.path;
                        imported.push({ name, grade: res && res.grade });
                        setScanStatus(idx, 'ok', res && res.grade ? `Imported · Grade ${res.grade}` : 'Imported');
                        check.checked = false;
                        wasDisabled.set(check, true); // done; keep it out of the next import
                        const row = byId(`scan-row-${idx}`);
                        if (row) row.classList.add('is-done');
                    } catch (err) {
                        const view = describeImportFailure(err);
                        failed.push({ err, view, path: item.path });
                        setScanStatus(idx, view.kind, view.badge, view.note);
                        // Retrying would give the same answer; let the user
                        // re-select it after fixing the folder.
                        check.checked = false;
                        if (err.code === 'already_installed') {
                            wasDisabled.set(check, true);
                            const row = byId(`scan-row-${idx}`);
                            if (row) row.classList.add('is-done');
                        }
                    }
                }
            });
        } finally {
            controls.forEach((c) => { c.disabled = Boolean(wasDisabled.get(c)); });
            updateImportButton();
        }

        notifyImportResults(imported, failed);
        if (imported.length) await refreshAfterSkillChange();
        if (imported.length && failed.every(({ err }) => err.code === 'already_installed')) closeModal('scan-skill-modal');
    }

    function notifyImportResults(imported, failed) {
        const total = imported.length + failed.length;
        if (!total) return;
        if (total === 1) {
            if (imported.length) {
                const { name, grade } = imported[0];
                toast(`Imported ${name}`, {
                    type: 'success',
                    detail: `${grade ? `Trust grade ${grade}. ` : ''}Recorded in ask.lock and linked into your agents.`,
                });
            } else {
                const { err, view } = failed[0];
                toast(err.message || 'Import failed', { type: view.kind, detail: err.detail });
            }
            return;
        }
        const lines = [];
        if (imported.length) lines.push(`Imported: ${imported.map((i) => i.name).join(', ')}`);
        failed.forEach(({ err, view, path }) => {
            const name = (err.data && err.data.name) || String(path).split(/[/\\]/).filter(Boolean).pop() || path;
            lines.push(`${name}: ${view.badge}`);
        });
        const already = failed.filter(({ err }) => err.code === 'already_installed').length;
        const problems = failed.length - already;
        const parts = [];
        if (already) parts.push(`${already} already installed`);
        if (problems) parts.push(`${problems} not imported`);
        const head = imported.length
            ? `Imported ${imported.length} skill${imported.length === 1 ? '' : 's'}`
            : 'No skills imported';
        const title = parts.length ? `${head} · ${parts.join(', ')}` : head;
        let type = 'success';
        if (problems) type = imported.length ? 'warning' : 'error';
        else if (!imported.length) type = 'warning';
        toast(title, { type, detail: lines.join('\n') });
    }

    // ------------------------------------------------------------------
    // Skill details
    // ------------------------------------------------------------------
    function switchDetailTab(tab) {
        document.querySelectorAll('.tab-btn[data-detail-tab]').forEach((b) => {
            const active = b.dataset.detailTab === tab;
            b.classList.toggle('active', active);
            b.setAttribute('aria-selected', String(active));
        });
        byId('detail-tab-info').hidden = tab !== 'info';
        byId('detail-tab-files').hidden = tab !== 'files';
        if (tab === 'files' && state.filesLoadedFor !== state.detailSkill) loadSkillFiles(state.detailSkill);
    }

    async function openDetailModal(name) {
        if (!name) return;
        state.detailSkill = name;
        state.filesLoadedFor = null;
        byId('detail-modal-title').textContent = name;
        switchDetailTab('info');
        setChildren(byId('detail-content'), loader('Loading documentation'));
        setChildren(byId('file-tree-root'));
        byId('file-content-header').textContent = 'Select a file to view';
        byId('file-content-code').textContent = '';
        renderSyncBadges(name);
        openModal('skill-detail-modal', '.modal-close');

        try {
            const data = await api(`/api/skills/readme?name=${encodeURIComponent(name)}`);
            if (state.detailSkill !== name) return;
            setChildren(byId('detail-content'), renderMarkdown((data && data.content) || ''));
        } catch (err) {
            if (state.detailSkill !== name) return;
            setChildren(byId('detail-content'), emptyState({
                icon: '📄',
                title: err.status === 404 ? 'No documentation' : 'Could not load documentation',
                text: err.status === 404 ? 'This skill has no SKILL.md, or it is not installed in an enabled agent directory.' : err.message,
            }));
        }
    }

    async function loadSkillFiles(name) {
        const root = byId('file-tree-root');
        setChildren(root, loader('Loading files'));
        try {
            const tree = await api(`/api/skills/files?skill=${encodeURIComponent(name)}`);
            if (state.detailSkill !== name) return;
            state.filesLoadedFor = name;
            const children = (tree && tree.children) || [];
            if (!children.length) {
                setChildren(root, h('div', { class: 'scan-empty', text: 'This skill has no files.' }));
                return;
            }
            setChildren(root, renderFileList(children, 0));
            const readme = root.querySelector('.file-tree-item[data-path="SKILL.md"]');
            if (readme) openFile(readme);
        } catch (err) {
            setChildren(root, h('div', { class: 'scan-empty is-error', text: err.message }));
        }
    }

    function renderFileList(nodes, depth) {
        return h('ul', { class: 'file-tree-list', role: depth ? 'group' : null },
            nodes.map((node) => {
                const isDir = node.type === 'dir';
                const icon = isDir ? '📁' : (node.type === 'symlink' ? '🔗' : '📄');
                const expanded = depth < 1;
                const item = h('button', {
                    type: 'button',
                    class: 'file-tree-item',
                    role: 'treeitem',
                    dataset: { action: 'file', path: node.path, type: node.type },
                    'aria-expanded': isDir ? String(expanded) : null,
                    title: node.path,
                },
                h('span', { class: 'file-icon', 'aria-hidden': 'true', text: icon }),
                h('span', { class: 'file-name', text: node.name }));
                const children = isDir && node.children && node.children.length ? renderFileList(node.children, depth + 1) : null;
                if (children) children.hidden = !expanded;
                return h('li', {}, item, children);
            }));
    }

    function isProseFile(path) {
        const base = String(path || '').split('/').pop().toLowerCase();
        if (!base.includes('.')) return true; // LICENSE, README, ...
        return /\.(md|markdown|mdx|txt|text|rst|adoc|org)$/.test(base);
    }

    async function openFile(el) {
        const path = el.dataset.path;
        if (el.dataset.type === 'dir') {
            const group = el.parentElement.querySelector(':scope > ul');
            if (group) {
                group.hidden = !group.hidden;
                el.setAttribute('aria-expanded', String(!group.hidden));
            }
            return;
        }
        document.querySelectorAll('.file-tree-item.active').forEach((e) => e.classList.remove('active'));
        el.classList.add('active');
        const code = byId('file-content-code');
        byId('file-content-header').textContent = path;
        // Prose wraps; code keeps its lines and scrolls horizontally.
        code.classList.toggle('is-prose', isProseFile(path));
        code.textContent = 'Loading…';
        const name = state.detailSkill;
        try {
            const data = await api(`/api/skills/files?skill=${encodeURIComponent(name)}&mode=content&path=${encodeURIComponent(path)}`);
            if (state.detailSkill !== name || !el.classList.contains('active')) return;
            const content = (data && data.content) || '';
            if (content.includes('\u0000')) code.textContent = '(binary file not shown)';
            else code.textContent = content || '(empty file)';
        } catch (err) {
            code.textContent = err.message;
        }
    }

    function renderSyncBadges(name) {
        const container = byId('detail-sync-status');
        const skill = state.skills.find((s) => s.name === name);
        const installedFor = new Set(skill ? skill.agents || [] : []);
        const supported = supportedAgents();
        setChildren(container, enabledTargets().map((target) => {
            const label = agentLabel(target.name);
            if (installedFor.has(target.name)) {
                return h('span', { class: 'sync-badge active', title: `Installed for ${label} (${displayDir(target.skills_dir)})` },
                    h('span', { 'aria-hidden': 'true', text: '✓' }), label);
            }
            if (!supported.has(target.name)) {
                return h('span', { class: 'sync-badge', title: `Not installed in ${displayDir(target.skills_dir)}` },
                    h('span', { 'aria-hidden': 'true', text: '○' }), label);
            }
            return h('button', {
                type: 'button',
                class: 'sync-badge',
                dataset: { action: 'agent-sync', skill: name, agent: target.name },
                title: `Add to ${label} (${displayDir(target.skills_dir)})`,
                'aria-label': `Add ${name} to ${label}`,
            }, h('span', { 'aria-hidden': 'true', text: '+' }), label);
        }));
    }

    // installForAgent makes a skill available to one more agent. A skill
    // that is already installed in the project is linked from the project's
    // skill store (no download, works for locally imported skills too); only
    // a skill that is not installed at all is installed from its exact
    // recorded source.
    async function installForAgent(name, agent, btn) {
        const skill = state.skills.find((s) => s.name === name);
        const installed = Boolean(skill && (skill.agents || []).length);
        await withBusy(btn, null, async () => {
            try {
                if (installed) {
                    const res = await api('/api/skills/link', { method: 'POST', body: { name, agent } });
                    toast((res && res.message) || `Added ${name} to ${agentLabel(agent)}`, { type: 'success' });
                } else {
                    await installSkill({ name: (skill && skill.install) || name, agent });
                    toast(`Installed ${name} for ${agentLabel(agent)}`, { type: 'success' });
                }
                await refreshAfterSkillChange();
                if (state.detailSkill === name) renderSyncBadges(name);
            } catch (err) {
                toastError(err, `Failed to add ${name} to ${agentLabel(agent)}`);
            }
        });
    }

    // ------------------------------------------------------------------
    // Safe markdown rendering (DOM nodes only, never HTML strings)
    // ------------------------------------------------------------------
    function renderInline(text) {
        const out = [];
        // Groups: 1-2 code, 3-4 bold, 5-6 link, 7-8 *em*, 9-10 _em_ (7 and 9
        // capture the preceding whitespace; no lookbehind for older WebKit).
        // Link destinations may contain balanced parentheses (two levels, as
        // in https://en.wikipedia.org/wiki/Foo_(bar)), like CommonMark.
        const re = /(`+)([^`]+?)\1|\*\*([^*]+)\*\*|__([^_]+)__|\[([^\]]+)\]\(((?:[^()\s]|\((?:[^()\s]|\([^()\s]*\))*\))+)(?:\s+"[^"]*")?\)|(^|\s)\*([^*\s][^*]*?)\*|(^|\s)_([^_\s][^_]*?)_/g;
        let last = 0;
        let m;
        while ((m = re.exec(text)) !== null) {
            if (m.index > last) out.push(text.slice(last, m.index));
            if (m[2] !== undefined) out.push(h('code', { text: m[2] }));
            else if (m[3] !== undefined || m[4] !== undefined) out.push(h('strong', { text: m[3] || m[4] }));
            else if (m[5] !== undefined) {
                const href = safeHref(m[6]);
                out.push(/^https?:/i.test(m[6]) && href !== '#'
                    ? h('a', { href, target: '_blank', rel: 'noopener noreferrer', text: m[5] })
                    : h('span', { text: m[5] }));
            } else if (m[8] !== undefined) {
                out.push(m[7], h('em', { text: m[8] }));
            } else if (m[10] !== undefined) {
                out.push(m[9], h('em', { text: m[10] }));
            }
            last = re.lastIndex;
        }
        if (last < text.length) out.push(text.slice(last));
        return out;
    }

    function renderMarkdown(src) {
        const frag = document.createDocumentFragment();
        let text = String(src).replace(/\r\n?/g, '\n');

        // YAML front matter -> definition list.
        const fm = /^---\n([\s\S]*?)\n---\n?/.exec(text);
        if (fm) {
            text = text.slice(fm[0].length);
            const rows = fm[1].split('\n')
                .map((line) => /^([A-Za-z0-9_-]+):\s*(.*)$/.exec(line))
                .filter(Boolean)
                .map((m) => [m[1], m[2].replace(/^["']|["']$/g, '')])
                .filter(([, v]) => v !== '');
            if (rows.length) {
                frag.appendChild(h('dl', { class: 'md-frontmatter' },
                    rows.map(([k, v]) => [h('dt', { text: k }), h('dd', { text: v })])));
            }
        }

        const lines = text.split('\n');
        let i = 0;
        let para = [];
        const flush = () => {
            if (para.length) {
                frag.appendChild(h('p', {}, renderInline(para.join(' '))));
                para = [];
            }
        };

        while (i < lines.length) {
            const line = lines[i];
            const fence = /^\s*(```|~~~)\s*([\w+-]*)\s*$/.exec(line);
            if (fence) {
                flush();
                const body = [];
                i++;
                while (i < lines.length && !lines[i].trim().startsWith(fence[1])) body.push(lines[i++]);
                i++;
                frag.appendChild(h('pre', { class: 'md-code' }, h('code', { text: body.join('\n') })));
                continue;
            }
            const heading = /^(#{1,6})\s+(.*?)\s*#*\s*$/.exec(line);
            if (heading) {
                flush();
                const level = Math.min(heading[1].length + 1, 6); // h1 is the modal title
                frag.appendChild(h(`h${level}`, {}, renderInline(heading[2])));
                i++;
                continue;
            }
            if (/^\s*([-*_])(\s*\1){2,}\s*$/.test(line)) {
                flush();
                frag.appendChild(h('hr'));
                i++;
                continue;
            }
            const listMatch = /^\s*([-*+]|\d+[.)])\s+/.exec(line);
            if (listMatch) {
                flush();
                const ordered = /\d/.test(listMatch[1]);
                const items = [];
                while (i < lines.length) {
                    const m = /^\s*([-*+]|\d+[.)])\s+(.*)$/.exec(lines[i]);
                    if (m) items.push(m[2]);
                    else if (lines[i].trim() && /^\s{2,}/.test(lines[i]) && items.length) items[items.length - 1] += ` ${lines[i].trim()}`;
                    else break;
                    i++;
                }
                frag.appendChild(h(ordered ? 'ol' : 'ul', {}, items.map((it) => {
                    const task = /^\[([ xX])\]\s+(.*)$/.exec(it);
                    return task
                        ? h('li', { class: 'md-task' }, h('input', { type: 'checkbox', disabled: true, checked: task[1] !== ' ' }), ' ', renderInline(task[2]))
                        : h('li', {}, renderInline(it));
                })));
                continue;
            }
            if (/^\s*>/.test(line)) {
                flush();
                const quote = [];
                while (i < lines.length && /^\s*>/.test(lines[i])) quote.push(lines[i++].replace(/^\s*>\s?/, ''));
                frag.appendChild(h('blockquote', {}, h('p', {}, renderInline(quote.join(' ')))));
                continue;
            }
            if (/^\s*\|.*\|\s*$/.test(line)) {
                flush();
                const rows = [];
                while (i < lines.length && /^\s*\|.*\|\s*$/.test(lines[i])) rows.push(lines[i++]);
                const cells = (r) => r.trim().replace(/^\||\|$/g, '').split('|').map((c) => c.trim());
                const body = rows.filter((r) => !/^\s*\|?\s*:?-{2,}/.test(r));
                if (body.length) {
                    const [head, ...rest] = body;
                    frag.appendChild(h('div', { class: 'md-table-wrap' }, h('table', { class: 'md-table' },
                        h('thead', {}, h('tr', {}, cells(head).map((c) => h('th', {}, renderInline(c))))),
                        h('tbody', {}, rest.map((r) => h('tr', {}, cells(r).map((c) => h('td', {}, renderInline(c)))))))));
                }
                continue;
            }
            if (!line.trim()) {
                flush();
                i++;
                continue;
            }
            para.push(line.trim());
            i++;
        }
        flush();
        if (!frag.childNodes.length) frag.appendChild(h('p', { class: 'muted', text: 'SKILL.md is empty.' }));
        return frag;
    }

    // ------------------------------------------------------------------
    // Icons
    // ------------------------------------------------------------------
    const EMOJI_RULES = [
        [['research', 'search'], '🔍'], [['brainstorm'], '💡'], [['test'], '🧪'], [['debug'], '🐛'],
        [['git'], '🐙'], [['doc', 'pdf'], '📝'], [['web', 'browser', 'scraper'], '🌐'],
        [['memory', 'remember'], '🧠'], [['tool', 'util'], '🛠️'], [['art', 'draw', 'image'], '🎨'],
        [['code', 'dev'], '💻'], [['plan', 'manage'], '📅'], [['review'], '👀'],
        [['sql', 'db', 'data'], '💾'], [['file', 'fs'], '📁'], [['weather'], '🌤️'],
        [['time', 'date'], '⏰'], [['chart', 'graph'], '📊'], [['mail', 'post'], '✉️'],
        [['user', 'profile'], '👤'], [['auth', 'login'], '🔐'], [['music', 'audio'], '🎵'],
        [['video', 'watch'], '📹'], [['game', 'play'], '🎮'], [['learn', 'guide'], '📚'],
        [['translate'], '🗣️'], [['calc', 'math'], '🧮'],
    ];

    function emojiFor(name) {
        const lower = String(name || '').toLowerCase();
        for (const [words, emoji] of EMOJI_RULES) {
            if (words.some((w) => lower.includes(w))) return emoji;
        }
        return '📦';
    }

    const emojiDataUri = (emoji) => `data:image/svg+xml,${encodeURIComponent(
        `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><text y=".9em" font-size="90">${emoji}</text></svg>`)}`;

    const OWNER_RE = /^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})$/;

    function githubOwner(item) {
        const candidates = [item.repo, item.full_name];
        for (const c of candidates) {
            if (c && c.includes('/')) {
                const owner = c.split('/')[0];
                if (OWNER_RE.test(owner)) return owner;
            }
        }
        const m = /^https:\/\/(?:www\.)?github\.com\/([^/?#]+)/i.exec(item.url || '');
        return m && OWNER_RE.test(m[1]) ? m[1] : '';
    }

    function skillIcon(item, className) {
        const fallback = emojiDataUri(emojiFor(item.name));
        const owner = githubOwner(item);
        const img = h('img', {
            class: className,
            src: owner ? `https://github.com/${owner}.png?size=64` : fallback,
            alt: '',
            loading: 'lazy',
            decoding: 'async',
            referrerpolicy: 'no-referrer',
        });
        if (owner) img.addEventListener('error', () => { img.src = fallback; }, { once: true });
        return img;
    }

    // ------------------------------------------------------------------
    // Settings actions
    // ------------------------------------------------------------------
    async function clearCache(btn) {
        await withBusy(btn, 'Clearing…', async () => {
            try {
                const res = await api('/api/cache/clear', { method: 'POST', body: {} });
                toast((res && res.message) || 'Cache cleared', { type: 'success' });
                loadStats({ silent: true });
            } catch (err) {
                toastError(err, 'Failed to clear cache');
            }
        });
    }

    async function resetPreferences() {
        const ok = await showConfirm('Reset preferences',
            'Reset theme, language, layout and refresh settings stored in this browser? The page will reload.',
            { confirmLabel: 'Reset' });
        if (!ok) return;
        prefs.clear();
        window.location.reload();
    }

    function changeRefreshInterval(value) {
        const interval = parseInt(value, 10) || 0;
        state.settings.refreshInterval = interval;
        prefs.set('ask-refresh-interval', interval);
        setupAutoRefresh();
        toast(interval ? `Auto-refresh every ${interval / 60000} min` : 'Auto-refresh turned off', { type: 'success' });
    }

    function setupAutoRefresh() {
        clearInterval(state.autoRefreshTimer);
        state.autoRefreshTimer = null;
        if (state.settings.refreshInterval <= 0) return;
        state.autoRefreshTimer = setInterval(() => {
            // Never refresh underneath the user.
            if (document.hidden || state.pending > 0 || topModal()) return;
            switch (state.view) {
                case 'dashboard': loadDashboard({ silent: true }); break;
                case 'skills': if (state.skillTab === 'installed') loadSkills({ silent: true }); break;
                case 'repos': loadRepos({ silent: true }); break;
                case 'agents': loadConfig({ silent: true }).then(renderAgents); break;
                default: break;
            }
        }, state.settings.refreshInterval);
    }

    // ------------------------------------------------------------------
    // Event wiring (delegated; no inline handlers anywhere)
    // ------------------------------------------------------------------
    const actions = {
        navigate: (el) => navigate(el.dataset.view),
        'browse-skills': () => { showView('skills'); applyViewMode(); switchSkillTab('available'); },
        'refresh-dashboard': (el) => refreshDashboard(el),
        'refresh-skills': (el) => refreshSkills(el),
        'refresh-repos': (el) => withSpin(el, () => loadRepos()),
        'refresh-agents': (el) => withSpin(el, async () => { await loadConfig(); renderAgents(); }),
        'skill-tab': (el) => switchSkillTab(el.dataset.tab),
        'view-mode': (el) => setViewMode(el.dataset.mode),
        'clear-search': () => clearSearch(),
        'clear-filters': () => clearFilters(),
        'open-scan': () => openScanModal(),
        'open-add-repo': () => openModal('add-repo-modal', '#repo-url'),
        'sync-all': (el) => syncRepo('', el),
        'sync-repo': (el) => syncRepo(el.dataset.name, el),
        'repo-skills': (el) => viewRepoSkills(el.dataset.name),
        'remove-repo': (el) => removeRepo(el.dataset.name, el),
        'skill-info': (el) => openDetailModal(el.dataset.name),
        uninstall: (el) => uninstallSkill(el.dataset.name, el),
        install: (el) => openInstallModal(el.dataset.ref),
        'agent-sync': (el) => installForAgent(el.dataset.skill, el.dataset.agent, el),
        'detail-tab': (el) => switchDetailTab(el.dataset.detailTab),
        file: (el) => openFile(el),
        'scan-select-all': () => selectAllScanResults(),
        'import-selected': (el) => importSelectedSkills(el),
        'clear-cache': (el) => clearCache(el),
        'reset-preferences': () => resetPreferences(),
        'close-modal': (el) => { const overlay = el.closest('.modal-overlay'); if (overlay) closeModal(overlay.id); },
        'confirm-ok': () => resolveConfirm(true),
        'confirm-cancel': () => resolveConfirm(false),
    };

    const changeHandlers = {
        filter: () => {
            if (state.skillTab === 'available') runSearch();
            else renderInstalled();
        },
        theme: (el) => changeTheme(el.value),
        language: (el) => changeLanguage(el.value),
        'refresh-interval': (el) => changeRefreshInterval(el.value),
        'agent-toggle': (el) => toggleAgent(el),
        'scan-check': () => updateImportButton(),
    };

    const submitHandlers = {
        'project-root': (form) => saveProjectRoot(form),
        'add-repo': (form) => addRepo(form),
        install: (form) => performInstall(form),
        scan: (form) => performScan(form),
    };

    function wireEvents() {
        document.addEventListener('click', (e) => {
            const el = e.target.closest('[data-action]');
            if (!el || el.disabled) return;
            const fn = actions[el.dataset.action];
            if (!fn) return;
            if (el.tagName === 'A') e.preventDefault();
            fn(el, e);
        });

        document.addEventListener('change', (e) => {
            const el = e.target.closest('[data-change]');
            if (!el) return;
            const fn = changeHandlers[el.dataset.change];
            if (fn) fn(el, e);
        });

        document.addEventListener('submit', (e) => {
            const form = e.target.closest('[data-submit]');
            if (!form) return;
            e.preventDefault();
            const fn = submitHandlers[form.dataset.submit];
            if (fn) fn(form, e);
        });

        // Close a modal when its backdrop (not its content) is clicked.
        document.querySelectorAll('.modal-overlay').forEach((overlay) => {
            overlay.addEventListener('mousedown', (e) => {
                if (e.target === overlay) closeModal(overlay.id);
            });
        });

        document.addEventListener('keydown', (e) => {
            if (e.key === 'Escape' && topModal()) {
                e.preventDefault();
                closeModal(topModal());
                return;
            }
            if (e.key === 'Tab' && topModal()) {
                trapFocus(e);
                return;
            }
            const typing = /^(INPUT|TEXTAREA|SELECT)$/.test((e.target && e.target.tagName) || '');
            if (e.key === '/' && !typing && !topModal() && !e.metaKey && !e.ctrlKey && !e.altKey) {
                e.preventDefault();
                if (state.view !== 'skills') navigate('skills');
                byId('skill-search').focus();
            }
        });

        const search = byId('skill-search');
        search.addEventListener('input', () => {
            state.query = search.value.trim();
            byId('search-clear').hidden = !search.value;
            if (state.skillTab === 'available') scheduleSearch();
            else renderInstalled();
        });
        search.addEventListener('keydown', (e) => {
            if (e.key === 'Enter' && state.skillTab === 'available') runSearch();
        });

        if (darkQuery && darkQuery.addEventListener) {
            darkQuery.addEventListener('change', () => { if (state.settings.theme === 'system') applyTheme(); });
        }
    }

    function init() {
        applyTheme();
        updateTranslations();
        syncSettingsControls();
        wireEvents();
        if (!API_TOKEN || API_TOKEN.startsWith('__')) {
            toast('This page was not served by ASK, so it cannot talk to the server. Open it via `ask serve`.', { type: 'error', timeout: 0 });
        }
        loadConfig({ silent: true });
        navigate(state.view);
        setupAutoRefresh();
    }

    if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', init);
    else init();
})();
