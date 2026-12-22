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
            review_project: 'Review project', guide_title: 'Project structure and agent instructions',
            guide_create: 'Create', guide_append: 'Append to', guide_copy: 'Copy', guide_saved: 'Saved',
            guide_ready: 'No changes suggested.', guide_preview: 'Suggested additions',
            guide_changed: 'The project changed. Review the updated preview.', guide_copied: 'Copied',
            guide_manual: 'Select the preview and copy it manually.', guide_check: 'Recheck', switch_project: 'Change project',
            origin_local: 'Local import', origin_unknown: 'Source unknown', info: 'Info', files: 'Files',
            verified_ok: 'Matches ask.lock', verified_modified: 'Local changes · Review before updating',
            verified_unknown: 'Unable to verify against ask.lock', upstream: 'View locked source ↗',
            dashboard: 'Dashboard', online: 'Online', offline: 'Offline', github_project: 'GitHub project',
            skills: 'Skills',
            repos: 'Repositories',
            agents: 'Agents',
            settings: 'Settings',
            dashboard_title: 'Project overview',
            search_btn: 'Search', discover: 'Search available skills', scan: 'Scan',
            scan_local: 'Scan Local Skills', import_disk: 'Import from disk',
            browse: 'Browse Skills', explore: 'Explore available skills',
            sync_source: 'Sync source', sync_repos: 'Sync Repos', update_sources: 'Update skill sources',
            manage_agents: 'Manage Agents', integrations: 'Configure integrations',
            installed: 'Installed', available: 'Available', more: 'Show more',
            link_hint: 'Add project skills locally. Existing files are kept.', select_all: 'Select all',
            add_skills: 'Add skills', reads_store: 'Reads the project store directly', adding: 'Adding…', linked: 'Added', failed: 'Failed', choose_agent: 'Choose an agent',
            target_agent: 'Target agent', all_agents: 'All enabled agents', all_repos: 'All repos', filter_agents: 'All agents',
            project_only: 'Project only', details: 'Details', conflict: 'Name in use', missing: 'Files missing',
            first_skill: 'Choose your first skill', pdf: 'Work with PDFs', docx: 'Edit Word documents',
            'webapp-testing': 'Test a web app', grade: 'Trust grade', 'security-warnings': 'Security warnings',
            updated: 'Updated', unchanged: 'Already installed', installing: 'Installing…', view: 'Source ↗',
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
            review_project: '检查项目', guide_title: '项目结构与智能体指南',
            guide_create: '创建', guide_append: '追加到', guide_copy: '复制', guide_saved: '已保存',
            guide_ready: '暂时没有需要补充的内容。', guide_preview: '建议补充的内容',
            guide_changed: '项目已变化，请重新核对预览。', guide_copied: '已复制',
            guide_manual: '请选中预览内容手动复制。', guide_check: '重新检查', switch_project: '切换项目',
            origin_local: '本地导入', origin_unknown: '来源未知', info: '详情', files: '文件',
            verified_ok: '内容与 ask.lock 一致', verified_modified: '本地有改动，更新前请先核对',
            verified_unknown: '无法与 ask.lock 核对', upstream: '查看锁定版本的原文 ↗',
            dashboard: '仪表板', online: '已连接', offline: '连接中断', github_project: 'GitHub 项目',
            skills: '技能管理',
            repos: '仓库管理',
            agents: '智能体',
            settings: '系统设置',
            dashboard_title: '项目概览',
            search_btn: '搜索', discover: '搜索可安装的技能', scan: '扫描',
            scan_local: '扫描本地技能', import_disk: '从本机导入',
            browse: '浏览技能', explore: '发现可安装的技能',
            sync_source: '同步来源', sync_repos: '同步仓库', update_sources: '更新本地索引',
            manage_agents: '管理智能体', integrations: '配置技能关联',
            installed: '已安装', available: '可安装', more: '显示更多',
            link_hint: '从当前项目关联技能，无需下载。已有文件会保留。', select_all: '全选',
            add_skills: '关联技能', reads_store: '直接读取项目存储目录', adding: '正在关联…', linked: '已关联', failed: '未能关联', choose_agent: '选择智能体',
            target_agent: '目标智能体', all_agents: '所有已启用的智能体', all_repos: '全部仓库', filter_agents: '全部智能体',
            project_only: '仅当前项目', details: '查看详情', conflict: '已存在同名技能', missing: '未找到文件',
            first_skill: '选择第一个技能', pdf: '处理 PDF 文件', docx: '编辑 Word 文档',
            'webapp-testing': '测试网页应用', grade: '信任评级', 'security-warnings': '安全警告',
            updated: '已更新', unchanged: '已安装，无需更新', installing: '正在安装…', view: '查看来源 ↗',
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
    const tr = (key) => translations[state.settings.language][key];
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
        if (text) text.textContent = tr(online ? 'online' : 'offline');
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
        if (!overlay || overlay.hidden || overlay.getAttribute('aria-busy') === 'true') return;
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
        setConnection(!byId('server-status').classList.contains('is-offline'));
        document.documentElement.lang = state.settings.language === 'zh' ? 'zh-CN' : 'en';
        document.querySelectorAll('[data-i18n]').forEach((el) => {
            const key = el.dataset.i18n;
            if (t[key]) el.textContent = t[key];
        });
        for (const [id, label] of [['skill-search', t.search_placeholder], ['dashboard-search', t.discover]]) {
            byId(id).placeholder = label;
            byId(id).setAttribute('aria-label', label);
        }
        document.querySelectorAll('.nav-item').forEach((el) => el.setAttribute('aria-label', t[el.dataset.view]));
        for (const [action, label] of [['open-scan', t.scan], ['refresh-skills', t.refresh_btn]]) {
            document.querySelector(`.skills-toolbar [data-action="${action}"]`).setAttribute('aria-label', label);
        }
        document.querySelector('[data-action="refresh-dashboard"]').title = t.refresh_btn;
        document.querySelector('#view-dashboard [data-action="switch-project"]').title = t.switch_project;
        document.title = `ASK · ${t[state.view]}`;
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
        if (view !== 'skills') cancelSearch();
        state.view = view;
        document.title = `ASK · ${tr(view)}`;
        byId('main').scrollTop = 0;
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
            case 'agents': loadAgents(); break;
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
            byId('dashboard-project').textContent = state.config.project_root_display || state.config.project_root;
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

    // The shared project store (.agents/skills) holds every installed skill;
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
                state.skills = [];
                resetSkillSearch();
                byId('dashboard-search').value = '';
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
    async function loadAgents(options) {
        await Promise.all([loadConfig(options), fetchSkills(options)]);
        renderAgents();
    }

    // Only the shared project store can supply an offline link. An existing
    // name at the destination is left alone, even if its source differs.
    function projectSkills() {
        return state.skills.filter((s) => (s.agents || []).some(isStoreTarget));
    }

    function coverage(agent, skills, dashboard = false) {
        if (!agent.enabled || isStoreTarget(agent.name) || !supportedAgents().has(agent.name) || !skills.length) return null;
        const count = skills.filter((s) => s.agents.includes(agent.name)).length;
        const label = `${dashboard ? agentLabel(agent.name) + ' ' : ''}${count}/${skills.length}`;
        if (count === skills.length) return h('span', { class: 'sync-badge active', text: '✓ ' + label });
        return button(label + ' · ' + tr('add_skills'), {
            action: 'link-picker', data: { agent: agent.name }, size: 'sm',
            aria: `${agentLabel(agent.name)} · ${tr('add_skills')}`,
        });
    }

    function openLinkPicker(agent) {
        const target = enabledTargets().find((t) => t.name === agent);
        if (!target) return;
        const modal = byId('link-modal');
        const missing = projectSkills().filter((s) => !s.agents.includes(agent));
        if (!missing.length) return;
        modal.dataset.agent = agent;
        modal.dataset.root = state.config.project_root;
        modal.dataset.dir = target.skills_dir;
        byId('link-title').textContent = agentLabel(agent) + ' · ' + tr('add_skills');
        byId('link-destination').textContent = state.config.project_root_display + ' → ' + displayDir(target.skills_dir);
        setChildren(byId('link-list'), missing.map((s) => h('label', { class: 'scan-result-item' },
            h('input', { type: 'checkbox', value: s.name, dataset: { change: 'link-check' } }),
            h('span', { class: 'scan-result-info' },
                h('span', { class: 'scan-result-name', text: s.name }),
                h('span', { class: 'scan-result-path', text: s.repo || s.path || s.name }),
                h('span', { class: 'scan-result-note', hidden: true })))));
        updateLinkSelection();
        openModal('link-modal', '#link-all');
    }

    function updateLinkSelection(selectAll) {
        const checks = Array.from(byId('link-list').querySelectorAll('input:enabled'));
        if (selectAll !== undefined) checks.forEach((c) => { c.checked = selectAll; });
        const count = checks.filter((c) => c.checked).length;
        byId('link-all').indeterminate = count > 0 && count < checks.length;
        byId('link-all').checked = count > 0 && count === checks.length;
        byId('link-submit').disabled = !count;
        byId('link-submit').textContent = `${tr('add_skills')} (${count})`;
    }

    async function linkSelected(form) {
        const modal = byId('link-modal');
        const { agent, root, dir } = modal.dataset;
        const checks = Array.from(form.querySelectorAll('#link-list input:checked:enabled'));
        if (!checks.length || modal.hasAttribute('aria-busy')) return;
        modal.setAttribute('aria-busy', 'true');
        const controls = form.querySelectorAll('input:enabled, button[type="button"]');
        controls.forEach((el) => { el.disabled = true; });
        let failed = 0;
        await withBusy(byId('link-submit'), tr('adding'), async () => {
            for (const check of checks) {
                const row = check.closest('label');
                const note = row.querySelector('.scan-result-note');
                try {
                    await api('/api/skills/link', { method: 'POST', body: {
                        name: check.value, agent, project_root: root, skills_dir: dir,
                    } });
                    row.classList.add('is-done');
                    check.checked = false;
                    note.textContent = '✓ ' + tr('linked');
                    note.classList.remove('is-error');
                } catch (err) {
                    failed++;
                    note.classList.add('is-error');
                    note.textContent = err.message;
                }
                note.hidden = false;
            }
            await refreshAfterSkillChange();
            if (state.view === 'agents') renderAgents();
        });
        controls.forEach((el) => { el.disabled = Boolean(el.closest('.is-done')); });
        modal.removeAttribute('aria-busy');
        updateLinkSelection();
        if (!failed) closeModal('link-modal');
        toast(`${agentLabel(agent)} · ${tr('linked')} ${checks.length - failed}` + (failed ? ` · ${tr('failed')} ${failed}` : ''),
            { type: failed ? 'error' : 'success' });
    }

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
        // Keep the project store and active agents above unused integrations.
        const sorted = agents.slice().sort((a, b) => (isStoreTarget(b.name) - isStoreTarget(a.name))
            || Number(b.enabled) - Number(a.enabled)
            || labelOf(a).localeCompare(labelOf(b), undefined, { sensitivity: 'base' }));
        const skills = projectSkills();
        setChildren(container, sorted.map((agent) => {
            const id = `agent-toggle-${agent.name.replace(/[^a-z0-9_-]/gi, '_')}`;
            const label = labelOf(agent);
            return h('div', { class: `agent-item${agent.enabled ? ' is-enabled' : ''}` },
                h('div', { class: 'agent-info' },
                    h(agent.reads_store ? 'span' : 'label', { class: 'agent-name', for: agent.reads_store ? null : id, text: label }),
                    h('span', { class: 'agent-path', text: displayDir(agent.skills_dir) }),
                    agent.reads_store ? h('span', { class: 'agent-note', text: tr('reads_store') }) : coverage(agent, skills),
                    agent.shared_with && agent.shared_with.length
                        ? h('span', { class: 'agent-note', text: `Also used by ${agent.shared_with.join(', ')}` })
                        : null),
                agent.reads_store ? null : h('label', { class: 'switch' },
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
            const status = state.settings.language === 'zh' ? (enabled ? '已启用' : '已停用') : (enabled ? 'enabled' : 'disabled');
            toast(`${agentLabel(name)} ${status}`, { type: 'success' });
            await Promise.all([loadConfig(), fetchSkills()]);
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
        await Promise.all([loadStats({ silent }), fetchSkills({ silent }), loadConfig({ silent })]);
        renderRecentSkills();
    }

    function agentSummary(skill) {
        if (!skill.path) return tr('missing');
        return skillAgents(skill).map(agentLabel).join(', ') || tr('project_only');
    }

    function renderRecentSkills() {
        const container = byId('recent-skills-list');
        if (!container) return;
        const skills = state.skills || [];
        const store = projectSkills();
        const row = byId('dashboard-agents');
        const badges = enabledTargets().map((t) => coverage(t, store, true)).filter(Boolean);
        row.hidden = !store.length;
        setChildren(row, badges, button(tr(badges.length ? 'manage_agents' : 'choose_agent'), {
            action: 'navigate', data: { view: 'agents' }, size: 'sm',
        }));
        const starter = !skills.length && state.skillsLoaded;
        byId('dashboard-skills-title').textContent = tr(starter ? 'first_skill' : 'installed_skills_title');
        if (starter) {
            setChildren(container, ['pdf', 'docx', 'webapp-testing'].map((name) => h('button', {
                type: 'button', class: 'recent-skill-card',
                dataset: { action: 'install', ref: 'anthropics/skills/skills/' + name },
            }, h('span', { class: 'recent-skill-text' },
                h('span', { class: 'recent-skill-name', text: tr(name) }),
                h('span', { class: 'recent-skill-agents', text: 'anthropics/' + name })),
            h('span', { class: 'starter-add', 'aria-hidden': 'true', text: '+' }))));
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
            h('span', { class: 'recent-skill-agents', text: agentSummary(skill) })))));
    }

    async function refreshDashboard(btn) {
        await withSpin(btn, () => loadDashboard());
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
            if (s.repo && state.skillTab === 'installed') repos.add(s.repo);
        });

        const fill = (select, values, allLabel, labelFn) => {
            const current = select.value;
            setChildren(select, h('option', { value: '' }, allLabel),
                Array.from(values).sort().map((v) => h('option', { value: v }, labelFn ? labelFn(v) : v)));
            select.value = values.has(current) ? current : '';
        };
        fill(agentSelect, agents, tr('filter_agents'), agentLabel);
        fill(repoSelect, repos, tr('all_repos'));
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
        // Same rule as the server's search: every word, in any order.
        const words = q.split(/[\s\-_/.,:]+/).filter(Boolean);
        if (words.length) {
            skills = skills.filter((s) => {
                const text = `${s.name}\n${s.description || ''}`.toLowerCase();
                return words.every((word) => text.includes(word));
            });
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
                            !skill.path ? badge(tr('missing')) : null,
                            skillAgents(skill).map((a) => badge(agentLabel(a), 'agent')),
                            skill.version ? badge(`v${skill.version}`) : null)))),
            h('p', { class: 'skill-description', text: skill.description || 'No description available.' }),
            h('div', { class: 'skill-actions' },
                button(tr('details'), { action: 'skill-info', data: { name: skill.name }, aria: `Show details for ${skill.name}` }),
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
        await Promise.all([fetchSkills({ silent: true }), loadStats({ silent: true }), loadConfig({ silent: true })]);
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
    function cancelSearch() {
        clearTimeout(state.searchTimer);
        if (state.searchController) state.searchController.abort();
        state.searchController = null;
    }

    function switchSkillTab(tab) {
        state.skillTab = tab === 'available' ? 'available' : 'installed';
        document.querySelectorAll('.tab-btn[data-tab]').forEach((b) => {
            const active = b.dataset.tab === state.skillTab;
            b.classList.toggle('active', active);
            b.setAttribute('aria-selected', String(active));
        });
        renderFilters();
        if (state.skillTab === 'installed') {
            cancelSearch();
            setNotice('');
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
        cancelSearch();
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
            const [data] = await Promise.all([
                api(`/api/skills/search?${params}`, { signal: controller.signal }),
                state.skillsLoaded ? null : fetchSkills({ silent: true }),
                state.repos.length ? null : loadRepoNames(),
            ]);
            if (controller !== state.searchController) return;
            renderFilters();
            renderSearchResults(data || { results: [] });
        } catch (err) {
            if (controller !== state.searchController || (err && err.name === 'AbortError')) return;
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
        cancelSearch();
        state.searchTimer = setTimeout(runSearch, SEARCH_DEBOUNCE_MS);
    }

    function renderSearchResults(data) {
        const list = byId('skills-list');
        const results = Array.isArray(data.results) ? data.results : [];
        const warnings = Array.isArray(data.warnings) ? data.warnings : [];

        let notice = '';
        if (results.length) {
            notice = state.settings.language === 'zh'
                ? `从${data.source === 'local' ? '已同步仓库' : '在线技能源'}找到 ${results.length} 个技能`
                : data.source === 'local'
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

        const installed = new Map(state.skills.filter((s) => s.path).map((s) => [s.name, s]));
        const card = (item) => {
            const existing = installed.get(item.name);
            const sameSource = existing && sameSkillSource(existing, item);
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
                    existing
                        ? button(sameSource ? '✓ ' + tr('details') : tr('conflict'), {
                            action: 'skill-info', data: { name: existing.name }, title: agentSummary(existing),
                        })
                        : item.install
                            ? button(tr('btn_install'), { variant: 'primary', action: 'install', data: { ref: item.install }, aria: `${tr('btn_install')} ${item.name}` })
                            : button(tr('sync_source'), { action: 'sync-repo', data: { name: item.repo } }),
                    viewUrl ? h('a', { class: 'btn btn-secondary', href: viewUrl, target: '_blank', rel: 'noopener noreferrer', 'aria-label': `${item.name} · ${tr('view')}` }, tr('view')) : null));
        };

        // Keep the initial DOM small even for repositories with hundreds of skills.
        setChildren(list);
        let shown = 0;
        const more = button(tr('more'), {});
        more.classList.add('show-more');
        function appendPage() {
            more.remove();
            const page = results.slice(shown, shown + 30).map(card);
            shown += page.length;
            list.append(...page);
            if (shown < results.length) {
                more.textContent = `${tr('more')} (${shown}/${results.length})`;
                list.append(more);
            }
            if (shown > page.length) page[0].querySelector('button').focus();
        }
        more.addEventListener('click', appendPage);
        appendPage();
    }

    // Compare repository and directory, ignoring the installed revision.
    function sameSkillSource(skill, item) {
        const source = (url) => {
            const m = /^https:\/\/(?:www\.)?github\.com\/([^/]+\/[^/]+)(?:\/tree\/[^/]+(?:\/(.+))?)?$/i.exec(url || '');
            return m ? m[1].replace(/\.git$/, '').toLowerCase() + '/' + (m[2] || '') : '';
        };
        const installed = source(skill.install);
        const candidate = source(item.url);
        if (installed && candidate) return installed === candidate;
        return Boolean(skill.repo && skill.repo === item.repo);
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

    function resetSkillSearch(query = '', repo = '') {
        byId('filter-agent').value = '';
        renderFilters();
        byId('filter-repo').value = repo;
        byId('skill-search').value = state.query = query;
        byId('search-clear').hidden = !query;
    }

    function showSkills(tab, query = '', repo = '') {
        showView('skills');
        applyViewMode();
        resetSkillSearch(query, repo);
        switchSkillTab(tab);
        byId('skill-search').focus();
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
            state.skillsLoaded = false;
            if (state.skillTab === 'available') await runSearch();
            else await loadSkills();
        });
    }

    // ------------------------------------------------------------------
    // Install
    // ------------------------------------------------------------------
    async function openInstallModal(ref) {
        byId('install-skill-name').value = ref || '';
        await loadConfig();
        const select = byId('install-skill-agent');
        if (!state.config) return;
        byId('install-project').textContent = state.config.project_root_display || state.config.project_root;
        const supported = supportedAgents();
        const targets = state.config.agent_targets.filter((t) => supported.has(t.name) && (t.enabled || !t.configured));
        const active = targets.filter((t) => t.enabled).map((t) => agentLabel(t.name));
        const defaultLabel = active.length ? `${tr('all_agents')} · ${active.join(', ')}` : tr('project_only');
        setChildren(select,
            h('option', { value: '' }, defaultLabel),
            targets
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

    // The security warnings of an installed skill as bullet lines ('' if none).
    function warningLines(data) {
        const warnings = data && Array.isArray(data.warnings) ? data.warnings : [];
        if (!warnings.length) return '';
        const lines = warnings.map((w) => `• ${w}`);
        if (data.more_warnings > 0) lines.push(`• +${data.more_warnings}`);
        return [`${tr('security-warnings')}:`, ...lines].join('\n');
    }

    async function performInstall(form) {
        const name = byId('install-skill-name').value.trim();
        const agent = byId('install-skill-agent').value;
        if (!name) {
            toast('Enter a skill name, URL or owner/repo', { type: 'error' });
            return;
        }
        await withBusy(form.querySelector('button[type="submit"]'), tr('installing'), async () => {
            try {
                const body = { name };
                if (agent) body.agent = agent;
                const result = await installSkill(body);
                closeModal('install-skill-modal');
                await refreshAfterSkillChange();
                const skill = state.skills.find((s) => s.name === result.name);
                const detail = [skill && agentSummary(skill), result.grade && `${tr('grade')} ${result.grade}`].filter(Boolean).join(' · ');
                const warnings = warningLines(result);
                toast(`${tr(result.outcome) || tr('installed')} ${result.name || name}`, {
                    type: warnings ? 'warning' : 'success',
                    detail: [detail, warnings].filter(Boolean).join('\n'),
                    timeout: warnings ? 20000 : 8000,
                    action: skill ? { label: tr('details'), run: () => openDetailModal(skill.name) } : null,
                });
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
        review: ['M13 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V9z', 'M13 2v7h7', 'm8 15 2.5 2.5L16 12'],
        plus: ['M5 12h14M12 5v14'],
        layers: ['m12 3 10 5-10 5L2 8z', 'm2 12 10 5 10-5', 'm2 16 10 5 10-5'],
        box: ['m12 2 9 5v10l-9 5-9-5V7z', 'm3 7 9 5 9-5M12 12v10M7.5 4.5l9 5'],
        search: ['M18 10.5a7.5 7.5 0 1 1-15 0 7.5 7.5 0 1 1 15 0', 'm16 16 5 5'],
        folder: ['M3 7V5a1 1 0 0 1 1-1h6l2 3h8a1 1 0 0 1 1 1v11a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1z', 'M3 10h18'],
        agents: ['M12 3v4M2 13v3m20-3v3M9 12v2m6-2v2M6 7h12a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V9a2 2 0 0 1 2-2z'],
        check: ['m5 12 4 4L19 6'],
        alert: ['M12 8v5m0 4h.01M22 12a10 10 0 1 1-20 0 10 10 0 1 1 20 0'],
        branch: ['M6 3v12m12-6a9 9 0 0 1-9 9M9 18a3 3 0 1 1-6 0 3 3 0 1 1 6 0M21 6a3 3 0 1 1-6 0 3 3 0 1 1 6 0'],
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
                        const warnings = warningLines(res);
                        imported.push({ name, grade: res && res.grade, warnings });
                        setScanStatus(idx, warnings ? 'warning' : 'ok', res && res.grade ? `Imported · Grade ${res.grade}` : 'Imported', warnings);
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
                const { name, grade, warnings } = imported[0];
                toast(`Imported ${name}`, {
                    type: warnings ? 'warning' : 'success',
                    detail: `${grade ? `Trust grade ${grade}. ` : ''}Recorded in ask.lock and linked into your agents.${warnings ? `\n${warnings}` : ''}`,
                    timeout: warnings ? 20000 : undefined,
                });
            } else {
                const { err, view } = failed[0];
                toast(err.message || 'Import failed', { type: view.kind, detail: err.detail });
            }
            return;
        }
        const lines = [];
        if (imported.length) lines.push(`Imported: ${imported.map((i) => i.name).join(', ')}`);
        imported.filter((i) => i.warnings).forEach((i) => lines.push(`${i.name}: ${i.warnings}`));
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
        else if (!imported.length || imported.some((i) => i.warnings)) type = 'warning';
        const timeout = imported.some((i) => i.warnings) ? 20000 : undefined;
        toast(title, { type, detail: lines.join('\n'), timeout });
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

    const guideURL = (target) => '/api/project/guide?' + new URLSearchParams({ lang: state.settings.language, target });

    async function reviewProject(target = '') {
        const body = byId('guide-body');
        const footer = byId('guide-actions');
        const pending = loader(tr('review_project'));
        setChildren(body, pending);
        setChildren(footer);
        openModal('guide-modal', '.modal-close');
        try {
            const report = await api(guideURL(target));
            if (!pending.isConnected) return;
            body.scrollTop = 0;
            const findings = report.findings.map((f) => {
                const [detail, ...commands] = f.detail.split('`');
                return h('div', { class: 'guide-finding' },
                    h('strong', { text: f.title }), h('p', { text: detail }),
                    commands.filter((_, i) => i % 2 === 0).map((cmd) => h('code', { text: cmd })));
            });
            const tabs = (report.guides || [report.target]).map((name) => {
                const tab = button(name, { action: 'review-project', size: 'sm', data: { target: name } });
                tab.setAttribute('aria-pressed', String(name === report.target));
                return tab;
            });
            setChildren(body,
                h('div', { class: 'guide-path' }, svgIcon('folder'), h('span', { text: report.project }),
                    button(tr('switch_project'), { action: 'switch-project', size: 'sm' })),
                h('div', { class: 'guide-targets' }, tabs),
                h('div', { class: 'guide-columns' },
                    findings.length ? h('div', { class: 'guide-notes' }, findings) : null,
                    report.markdown ? h('div', { class: 'guide-additions' },
                        h('strong', {}, svgIcon('plus'), tr('guide_preview')),
                        h('pre', { id: 'guide-preview', tabindex: '0', text: report.markdown })) : null));
            footer.append(button(tr('guide_check'), { action: 'review-project', data: { target } }));
            if (!report.markdown) {
                if (!findings.length) body.append(h('p', { text: tr('guide_ready') }));
                return;
            }
            footer.append(button(tr('guide_copy'), { action: 'copy-guide' }),
                button(tr(report.exists ? 'guide_append' : 'guide_create') + ' ' + report.target,
                    { action: 'apply-guide', variant: 'primary', data: { target: report.target, revision: report.revision } }));
        } catch (err) {
            if (pending.isConnected) setChildren(body, h('p', { text: err.message }));
        }
    }

    async function applyGuide(btn) {
        const modal = byId('guide-modal');
        modal.setAttribute('aria-busy', 'true');
        for (const control of modal.querySelectorAll('button')) control.disabled = true;
        try {
            const data = await api(guideURL(btn.dataset.target), { method: 'POST', body: { revision: btn.dataset.revision } });
            toast(tr('guide_saved') + ' · ' + data.target, { type: 'success' });
        } catch (err) {
            if (err.status !== 409) { toastError(err); return; }
            toast(tr('guide_changed'), { type: 'error' });
            await reviewProject();
            return;
        } finally {
            modal.removeAttribute('aria-busy');
            for (const control of modal.querySelectorAll('button')) control.disabled = false;
        }
        await reviewProject(btn.dataset.target);
    }

    function renderOrigin(data) {
        const origin = byId('detail-origin');
        const source = data.source_kind === 'local' ? [tr('origin_local'), data.source].filter(Boolean).join(' · ')
            : (data.source || tr('origin_unknown')).replace(/^https:\/\/github\.com\//, '');
        const version = [data.source_record, data.ref, data.commit && data.commit.slice(0, 12)].filter(Boolean);
        setChildren(origin,
            h('div', { class: 'origin-top' },
                h('strong', {}, svgIcon(data.source_kind === 'local' ? 'folder' : 'branch'), source),
                data.source_url ? h('a', { href: data.source_url, target: '_blank', rel: 'noopener noreferrer', text: tr('upstream') }) : null),
            h('div', { class: 'origin-meta' },
                version.length ? h('code', { text: version.join(' · '), title: data.commit }) : null,
                h('span', { class: 'origin-' + data.verified },
                    svgIcon(data.verified === 'ok' ? 'check' : 'alert'),
                    tr('verified_' + data.verified) || tr('verified_unknown'))));
        origin.hidden = false;
    }

    async function openDetailModal(name) {
        if (!name) return;
        state.detailSkill = name;
        state.filesLoadedFor = null;
        byId('detail-modal-title').textContent = name;
        switchDetailTab('info');
        byId('detail-origin').hidden = true;
        setChildren(byId('detail-content'), loader('Loading documentation'));
        setChildren(byId('file-tree-root'));
        byId('file-content-header').textContent = 'Select a file to view';
        byId('file-content-code').textContent = '';
        renderSyncBadges(name);
        openModal('skill-detail-modal', '.modal-close');

        try {
            const data = await api(`/api/skills/readme?name=${encodeURIComponent(name)}`);
            if (state.detailSkill !== name) return;
            renderOrigin(data);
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
                    rows.map(([k, v]) => [h('dt', { text: state.settings.language === 'zh' ? ({ name: '名称', description: '用途', version: '版本', license: '许可', author: '作者' })[k] || k : k }), h('dd', { text: v })])));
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
                case 'agents': loadAgents({ silent: true }); break;
                default: break;
            }
        }, state.settings.refreshInterval);
    }

    // ------------------------------------------------------------------
    // Event wiring (delegated; no inline handlers anywhere)
    // ------------------------------------------------------------------
    const actions = {
        navigate: (el) => navigate(el.dataset.view),
        'browse-skills': () => showSkills('available'),
        'installed-skills': () => showSkills('installed'),
        'review-project': (el) => reviewProject(el.dataset.target),
        'switch-project': () => {
            closeModal('guide-modal');
            navigate('settings');
            byId('system-project-root').select();
        },
        'apply-guide': (el) => withBusy(el, null, () => applyGuide(el)),
        'copy-guide': async () => {
            try {
                await navigator.clipboard.writeText(byId('guide-preview').textContent);
                toast(tr('guide_copied'), { type: 'success' });
            } catch (_) { toast(tr('guide_manual')); }
        },
        'refresh-dashboard': (el) => refreshDashboard(el),
        'refresh-skills': (el) => refreshSkills(el),
        'refresh-repos': (el) => withSpin(el, () => loadRepos()),
        'refresh-agents': (el) => withSpin(el, () => loadAgents()),
        'skill-tab': (el) => switchSkillTab(el.dataset.tab),
        'view-mode': (el) => setViewMode(el.dataset.mode),
        'clear-search': () => clearSearch(),
        'clear-filters': () => clearFilters(),
        'open-scan': () => openScanModal(),
        'open-add-repo': () => openModal('add-repo-modal', '#repo-url'),
        'sync-all': (el) => syncRepo('', el),
        'sync-repo': (el) => syncRepo(el.dataset.name, el),
        'repo-skills': (el) => showSkills('available', '', el.dataset.name),
        'remove-repo': (el) => removeRepo(el.dataset.name, el),
        'skill-info': (el) => openDetailModal(el.dataset.name),
        uninstall: (el) => uninstallSkill(el.dataset.name, el),
        install: (el) => openInstallModal(el.dataset.ref),
        'link-picker': (el) => openLinkPicker(el.dataset.agent),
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
        'link-check': () => updateLinkSelection(),
        'link-all': (el) => updateLinkSelection(el.checked),
        'agent-toggle': (el) => toggleAgent(el),
        'scan-check': () => updateImportButton(),
    };

    const submitHandlers = {
        discover: () => showSkills('available', byId('dashboard-search').value.trim()),
        'project-root': (form) => saveProjectRoot(form),
        'add-repo': (form) => addRepo(form),
        'link-selected': (form) => linkSelected(form),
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
        document.querySelectorAll('[data-icon]').forEach((el) => el.append(svgIcon(el.dataset.icon)));
        updateTranslations();
        syncSettingsControls();
        wireEvents();
        if (!API_TOKEN || API_TOKEN.startsWith('__')) {
            toast('This page was not served by ASK, so it cannot talk to the server. Open it via `ask serve`.', { type: 'error', timeout: 0 });
        }
        if (['skills', 'repos'].includes(state.view)) loadConfig({ silent: true });
        navigate(state.view);
        setupAutoRefresh();
    }

    if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', init);
    else init();
})();
