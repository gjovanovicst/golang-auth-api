(function () {
    'use strict';

    var panel = document.getElementById('assistantPanel');
    if (!panel) return;

    var launcher = document.getElementById('assistantLauncher');
    var messagesEl = document.getElementById('assistantMessages');
    var form = document.getElementById('assistantForm');
    var input = document.getElementById('assistantInput');
    var sendBtn = document.getElementById('assistantSend');
    var stopBtn = document.getElementById('assistantStop');
    var newBtn = document.getElementById('assistantNew');
    var deleteBtn = document.getElementById('assistantDelete');
    var historyToggle = document.getElementById('assistantHistoryToggle');
    var maximizeBtn = document.getElementById('assistantMaximize');
    var resizeHandle = document.getElementById('assistantResizeHandle');
    var attachBtn = document.getElementById('assistantAttach');
    var fileInput = document.getElementById('assistantFiles');
    var attachmentsEl = document.getElementById('assistantAttachments');
    var commandMenu = document.getElementById('assistantSlashMenu');
    var historyPanel = document.getElementById('assistantHistoryPanel');
    var historyList = document.getElementById('assistantHistoryList');
    var errorBox = document.getElementById('assistantError');
    var unavailableBox = document.getElementById('assistantUnavailable');
    var usageEl = document.getElementById('assistantUsage');
    var statusBadge = document.getElementById('assistantStatusBadge');

    var storageKey = 'authapi.assistant.conversation';
    var widthKey = 'authapi.assistant.width';
    var minPanelWidth = 360;
    var pendingFiles = [];
    var previewURLs = [];
    var maxImages = 3;
    var maxImageBytes = 5 * 1024 * 1024;
    var maxTotalImageBytes = 10 * 1024 * 1024;
    var slashCommands = [
        {name: 'help', description: 'Show available slash commands'},
        {name: 'new', description: 'Start a new chat (current stays in History)'},
        {name: 'clear', description: 'Delete the current chat after confirmation'},
        {name: 'history', description: 'Toggle chat history'},
        {name: 'attach', description: 'Attach images'},
        {name: 'usage', description: 'Show token usage'},
        {name: 'status', description: 'Show assistant status and usage'}
    ];
    var conversationId = null;
    var status = {available: false, reason: 'Checking assistant availability…'};
    var sending = false;
    var abortController = null;
    var stopTimer = null;
    var stopRequested = false;
    var toolCards = new Map();
    var historyLoaded = false;

    function clampPanelWidth(width) {
        var max = Math.max(minPanelWidth, window.innerWidth);
        return Math.min(Math.max(width, minPanelWidth), max);
    }

    function setPanelWidth(width, persist) {
        var clamped = clampPanelWidth(width);
        panel.style.width = clamped + 'px';
        if (persist) {
            try { localStorage.setItem(widthKey, String(Math.round(clamped))); } catch (e) { /* ignore */ }
        }
        return clamped;
    }

    function restorePanelWidth() {
        if (panel.classList.contains('assistant-maximized')) return;
        var stored = 0;
        try { stored = parseInt(localStorage.getItem(widthKey) || '', 10); } catch (e) { stored = 0; }
        if (stored > 0) setPanelWidth(stored, false);
    }

    function setMaximized(on) {
        panel.classList.toggle('assistant-maximized', !!on);
        if (maximizeBtn) {
            maximizeBtn.setAttribute('aria-pressed', on ? 'true' : 'false');
            maximizeBtn.title = on ? 'Restore assistant size' : 'Maximize assistant';
            maximizeBtn.setAttribute('aria-label', maximizeBtn.title);
            var icon = maximizeBtn.querySelector('i');
            if (icon) icon.className = on ? 'bi bi-fullscreen-exit' : 'bi bi-arrows-fullscreen';
        }
        if (!on) restorePanelWidth();
    }

    function setupPanelResize() {
        if (!panel || !resizeHandle) return;
        restorePanelWidth();
        if (maximizeBtn) maximizeBtn.addEventListener('click', function () {
            setMaximized(!panel.classList.contains('assistant-maximized'));
        });
        var resizing = false;
        var startX = 0;
        var startWidth = 0;
        function begin(event) {
            if (panel.classList.contains('assistant-maximized')) setMaximized(false);
            resizing = true;
            startX = event.clientX;
            startWidth = panel.getBoundingClientRect().width;
            resizeHandle.classList.add('active');
            document.body.classList.add('assistant-resizing');
            if (resizeHandle.setPointerCapture) {
                try { resizeHandle.setPointerCapture(event.pointerId); } catch (e) { /* ignore */ }
            }
            event.preventDefault();
        }
        function move(event) {
            if (!resizing) return;
            setPanelWidth(startWidth + (startX - event.clientX), false);
        }
        function end(event) {
            if (!resizing) return;
            resizing = false;
            resizeHandle.classList.remove('active');
            document.body.classList.remove('assistant-resizing');
            if (event && resizeHandle.releasePointerCapture && resizeHandle.hasPointerCapture) {
                try { if (resizeHandle.hasPointerCapture(event.pointerId)) resizeHandle.releasePointerCapture(event.pointerId); } catch (e) { /* ignore */ }
            }
            var finalWidth = panel.getBoundingClientRect().width;
            setPanelWidth(finalWidth, true);
        }
        resizeHandle.addEventListener('pointerdown', begin);
        resizeHandle.addEventListener('pointermove', move);
        resizeHandle.addEventListener('pointerup', end);
        resizeHandle.addEventListener('pointercancel', end);
        resizeHandle.addEventListener('keydown', function (event) {
            if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return;
            event.preventDefault();
            if (panel.classList.contains('assistant-maximized')) setMaximized(false);
            var delta = event.key === 'ArrowLeft' ? 24 : -24;
            setPanelWidth(panel.getBoundingClientRect().width + delta, true);
        });
        window.addEventListener('resize', function () {
            if (panel.classList.contains('assistant-maximized')) return;
            var current = panel.getBoundingClientRect().width;
            if (current > window.innerWidth) setPanelWidth(window.innerWidth, true);
        });
    }

    function csrfToken() {
        var meta = document.querySelector('meta[name="csrf-token"]');
        return meta ? meta.content : '';
    }

    function showError(message) {
        if (!errorBox) return;
        errorBox.textContent = message || '';
        errorBox.classList.toggle('d-none', !message);
    }

    function scrollMessages() {
        messagesEl.scrollTop = messagesEl.scrollHeight;
    }

    function addWelcome() {
        messagesEl.textContent = '';
        var welcome = document.createElement('div');
        welcome.className = 'assistant-welcome';
        welcome.textContent = 'Ask about this page, users, teams, applications or activity in your active organisation. Type /help for local slash commands. The assistant runs with your admin permissions and sends your prompt plus the current page path/page to the configured provider. Never paste secrets.';
        messagesEl.appendChild(welcome);
    }

    function addUserBubble(text) {
        var row = document.createElement('div');
        row.className = 'assistant-msg assistant-msg-user';
        var content = document.createElement('div');
        content.className = 'assistant-msg-content';
        content.textContent = text;
        row.appendChild(content);
        messagesEl.appendChild(row);
        scrollMessages();
        return content;
    }

    function addAssistantBubble() {
        var row = document.createElement('div');
        row.className = 'assistant-msg assistant-msg-assistant';
        var content = document.createElement('div');
        content.className = 'assistant-msg-content';
        var tools = document.createElement('div');
        tools.className = 'assistant-tools';
        var answer = document.createElement('div');
        answer.className = 'assistant-answer';
        content.appendChild(tools);
        content.appendChild(answer);
        row.appendChild(content);
        messagesEl.appendChild(row);
        scrollMessages();
        return {row: row, content: content, tools: tools, answer: answer};
    }

    function ensureToolCard(state, id, name, statusText) {
        var key = id || ('tool-' + (state.tools.children.length + 1));
        var card = toolCards.get(key);
        if (!card) {
            card = document.createElement('div');
            card.className = 'assistant-tool-card';
            var icon = document.createElement('i');
            icon.className = 'bi bi-hourglass-split';
            card.appendChild(icon);
            var label = document.createElement('span');
            label.className = 'assistant-tool-name';
            label.textContent = name || 'tool';
            card.appendChild(label);
            var extra = document.createElement('span');
            extra.className = 'assistant-tool-status text-muted ms-auto';
            extra.textContent = statusText || 'running…';
            card.appendChild(extra);
            state.tools.appendChild(card);
            toolCards.set(key, card);
        }
        return card;
    }

    function markToolCard(id, name, ok) {
        var card = toolCards.get(id);
        if (!card) {
            card = ensureToolCard({tools: messagesEl.querySelector('.assistant-tools') || messagesEl}, id, name, '');
        }
        var icon = card.querySelector('i');
        var statusText = card.querySelector('.assistant-tool-status');
        if (icon) {
            icon.className = ok ? 'bi bi-check-circle text-success' : 'bi bi-x-circle text-danger';
        }
        if (statusText) {
            statusText.textContent = ok ? 'done' : 'failed';
        }
    }

    function renderActionCard(action) {
        if (!action || !action.id) return;
        var card = document.createElement('div');
        card.className = 'assistant-action-card';
        card.setAttribute('role', 'group');
        card.setAttribute('aria-label', 'Pending assistant action');

        var summary = document.createElement('div');
        summary.className = 'assistant-action-summary';
        summary.textContent = action.summary || 'Proposed action';
        card.appendChild(summary);

        var target = document.createElement('div');
        target.className = 'assistant-action-target small';
        target.textContent = 'Target: ' + (action.target || 'unknown') + ' · expires ' + (action.expires_at ? new Date(action.expires_at).toLocaleTimeString() : 'soon');
        card.appendChild(target);

        var result = document.createElement('div');
        result.className = 'assistant-action-result small';
        card.appendChild(result);

        var actions = document.createElement('div');
        actions.className = 'assistant-action-actions';
        var input = null;
        if (action.requires_typed_confirmation) {
            input = document.createElement('input');
            input.type = 'text';
            input.className = 'form-control form-control-sm';
            input.style.maxWidth = '150px';
            input.placeholder = action.confirmation_word || 'DELETE';
            input.setAttribute('aria-label', 'Type ' + (action.confirmation_word || 'DELETE') + ' to confirm');
            actions.appendChild(input);
        }
        var confirmBtn = document.createElement('button');
        confirmBtn.type = 'button';
        confirmBtn.className = 'btn btn-sm btn-danger';
        confirmBtn.textContent = 'Confirm';
        var cancelBtn = document.createElement('button');
        cancelBtn.type = 'button';
        cancelBtn.className = 'btn btn-sm btn-outline-secondary';
        cancelBtn.textContent = 'Cancel';
        actions.appendChild(confirmBtn);
        actions.appendChild(cancelBtn);
        card.appendChild(actions);
        messagesEl.appendChild(card);
        scrollMessages();

        function finish(status, message) {
            confirmBtn.disabled = true;
            cancelBtn.disabled = true;
            if (input) input.disabled = true;
            result.textContent = message || '';
            if (status === 'cancelled') {
                card.classList.remove('border-warning-subtle');
                card.style.opacity = '0.75';
            }
        }
        function post(kind, body) {
            confirmBtn.disabled = true;
            cancelBtn.disabled = true;
            if (input) input.disabled = true;
            return fetch('/gui/assistant/actions/' + encodeURIComponent(action.id) + '/' + kind, {
                method: 'POST',
                credentials: 'same-origin',
                headers: {'Content-Type': 'application/json', 'Accept': 'application/json', 'X-CSRF-Token': csrfToken()},
                body: JSON.stringify(body || {})
            }).then(function (res) {
                return res.json().catch(function () { return {}; }).then(function (payload) {
                    if (!res.ok) throw new Error(payload.error || 'Could not process the action');
                    return payload;
                });
            });
        }
        confirmBtn.addEventListener('click', function () {
            if (action.requires_typed_confirmation && (!input || input.value.trim() !== (action.confirmation_word || 'DELETE'))) {
                showError('Type ' + (action.confirmation_word || 'DELETE') + ' to confirm this action.');
                confirmBtn.disabled = false;
                cancelBtn.disabled = false;
                if (input) input.disabled = false;
                return;
            }
            showError('');
            post('confirm', {confirmation: input ? input.value : ''}).then(function (payload) {
                finish('completed', 'Executed: ' + (payload.result || 'done'));
            }).catch(function (err) {
                showError(err.message || 'The action could not be confirmed');
                confirmBtn.disabled = false;
                cancelBtn.disabled = false;
                if (input) input.disabled = false;
            });
        });
        cancelBtn.addEventListener('click', function () {
            showError('');
            post('cancel', {}).then(function () {
                finish('cancelled', 'Cancelled — no changes were made.');
            }).catch(function (err) {
                showError(err.message || 'The action could not be cancelled');
                confirmBtn.disabled = false;
                cancelBtn.disabled = false;
                if (input) input.disabled = false;
            });
        });
    }

    function usageSummaryText(data) {
        var w = (data && data.window) || {};
        var text = 'Usage (30 days): ' + (w.input_tokens || 0) + ' in / ' + (w.output_tokens || 0) + ' out tokens';
        text += ' · today: ' + ((data && data.daily_tokens) || 0);
        if (data && data.daily_limit > 0) text += ' / ' + data.daily_limit;
        if (data && data.organization_daily_limit > 0) {
            text += ' · org today: ' + ((data && data.organization_daily_tokens) || 0) + ' / ' + data.organization_daily_limit;
        }
        if (data && data.organization_monthly_limit > 0) {
            text += ' · org month: ' + ((data && data.organization_monthly_tokens) || 0) + ' / ' + data.organization_monthly_limit;
        }
        if (data && data.warning) text += ' · ' + data.warning;
        return text;
    }

    function refreshUsage() {
        if (!usageEl) return;
        fetch('/gui/assistant/usage', {
            method: 'GET',
            credentials: 'same-origin',
            headers: {'Accept': 'application/json'}
        }).then(function (res) {
            if (!res.ok) throw new Error('usage');
            return res.json();
        }).then(function (data) {
            if (!data) return;
            usageEl.textContent = usageSummaryText(data);
            usageEl.classList.remove('d-none');
        }).catch(function () { /* usage is non-critical */ });
    }

    function showLocalNote(text) {
        var state = addAssistantBubble();
        state.answer.textContent = text;
        state.finished = true;
        scrollMessages();
    }

    function hideSlashMenu() {
        if (!commandMenu) return;
        commandMenu.classList.add('d-none');
        commandMenu.textContent = '';
    }

    function updateSlashMenu() {
        if (!commandMenu || !input) return;
        var text = input.value || '';
        if (text.charAt(0) !== '/' || /\s/.test(text)) {
            hideSlashMenu();
            return;
        }
        var query = text.slice(1).toLowerCase();
        var matches = slashCommands.filter(function (command) { return command.name.indexOf(query) === 0; });
        if (!matches.length) {
            hideSlashMenu();
            return;
        }
        commandMenu.textContent = '';
        matches.forEach(function (command) {
            var button = document.createElement('button');
            button.type = 'button';
            button.className = 'assistant-slash-command';
            button.setAttribute('role', 'option');
            var name = document.createElement('code');
            name.textContent = '/' + command.name;
            button.appendChild(name);
            var description = document.createElement('span');
            description.className = 'text-muted';
            description.textContent = command.description;
            button.appendChild(description);
            button.addEventListener('click', function () {
                input.value = '/' + command.name + ' ';
                hideSlashMenu();
                input.focus();
            });
            commandMenu.appendChild(button);
        });
        commandMenu.classList.remove('d-none');
    }

    function completeFirstSlashCommand() {
        if (!commandMenu) return;
        var first = commandMenu.querySelector('button');
        if (first) first.click();
    }

    function slashHelpText() {
        var lines = ['Slash commands are handled locally and are never sent to the model:', ''];
        slashCommands.forEach(function (command) {
            lines.push('/' + command.name + ' — ' + command.description);
        });
        return lines.join('\n');
    }

    function showStatusNote() {
        var availability = status.available ? 'available' : ('unavailable: ' + (status.reason || 'unknown reason'));
        var details = 'Assistant: ' + availability;
        if (status.provider) details += '\nProvider: ' + status.provider;
        if (status.model) details += '\nModel: ' + status.model;
        if (status.provider_source) {
            details += '\nProvider source: ' + (status.provider_source === 'organization' ? 'organisation BYO' : 'deployment default');
        }
        if (status.warning) details += '\nWarning: ' + status.warning;
        fetch('/gui/assistant/usage', {
            method: 'GET', credentials: 'same-origin', headers: {'Accept': 'application/json'}
        }).then(function (res) { return res.ok ? res.json() : null; })
            .then(function (data) { if (data) details += '\n' + usageSummaryText(data); })
            .catch(function () { /* status still useful */ })
            .finally(function () { showLocalNote(details); });
    }

    function handleSlashCommand(text) {
        var trimmed = (text || '').trim();
        if (!trimmed || trimmed.charAt(0) !== '/') return false;
        var parts = trimmed.split(/\s+/);
        var command = parts[0].slice(1).toLowerCase();
        var known = slashCommands.some(function (item) { return item.name === command; });
        if (!known) {
            showError('Unknown slash command. Type /help for available commands.');
            return true;
        }
        if (parts.length > 1) {
            showError('/' + command + ' does not take arguments.');
            return true;
        }
        showError('');
        if (input) input.value = '';
        hideSlashMenu();
        if (command === 'help') {
            showLocalNote(slashHelpText());
        } else if (command === 'new') {
            resetConversation();
            if (input) input.focus();
        } else if (command === 'clear') {
            if (!conversationId) {
                resetConversation();
            } else if (window.confirm('Delete the current conversation? This cannot be undone.')) {
                deleteConversation();
            } else if (input) {
                input.value = trimmed;
            }
        } else if (command === 'history') {
            if (historyToggle) historyToggle.click();
        } else if (command === 'attach') {
            if (fileInput) fileInput.click();
        } else if (command === 'usage') {
            fetch('/gui/assistant/usage', {
                method: 'GET', credentials: 'same-origin', headers: {'Accept': 'application/json'}
            }).then(function (res) { return res.ok ? res.json() : null; })
                .then(function (data) { if (data) showLocalNote(usageSummaryText(data)); })
                .catch(function () { showError('Could not load assistant usage.'); });
        } else if (command === 'status') {
            showStatusNote();
        }
        return true;
    }

    function allowedImageFile(file) {
        var type = (file.type || '').toLowerCase();
        if (type === 'image/png' || type === 'image/jpeg' || type === 'image/webp') return true;
        var name = (file.name || '').toLowerCase();
        return /\.(png|jpe?g|webp)$/.test(name);
    }

    function addImageFiles(files) {
        var incoming = Array.prototype.slice.call(files || []);
        if (!incoming.length) return;
        var total = pendingFiles.reduce(function (sum, f) { return sum + f.size; }, 0);
        for (var i = 0; i < incoming.length; i++) {
            var file = incoming[i];
            if (pendingFiles.length >= maxImages) {
                showError('You can attach at most ' + maxImages + ' images per message.');
                break;
            }
            if (!allowedImageFile(file)) {
                showError('Only PNG, JPEG and WebP images are supported.');
                continue;
            }
            if (file.size > maxImageBytes) {
                showError('Each image must be 5 MB or smaller.');
                continue;
            }
            if (total + file.size > maxTotalImageBytes) {
                showError('Attached images may total at most 10 MB.');
                continue;
            }
            pendingFiles.push(file);
            total += file.size;
        }
        if (fileInput) fileInput.value = '';
        renderAttachments();
    }

    function renderAttachments() {
        if (!attachmentsEl) return;
        previewURLs.forEach(function (url) { try { URL.revokeObjectURL(url); } catch (e) { /* ignore */ } });
        previewURLs = [];
        attachmentsEl.textContent = '';
        if (!pendingFiles.length) {
            attachmentsEl.classList.add('d-none');
            return;
        }
        attachmentsEl.classList.remove('d-none');
        pendingFiles.forEach(function (file, index) {
            var wrap = document.createElement('div');
            wrap.className = 'assistant-attachment';
            var img = document.createElement('img');
            var url = URL.createObjectURL(file);
            previewURLs.push(url);
            img.src = url;
            img.alt = file.name || ('image ' + (index + 1));
            wrap.appendChild(img);
            var remove = document.createElement('button');
            remove.type = 'button';
            remove.className = 'btn btn-danger btn-sm assistant-attachment-remove';
            remove.title = 'Remove image';
            remove.setAttribute('aria-label', 'Remove ' + (file.name || 'image'));
            remove.textContent = '×';
            remove.addEventListener('click', function () {
                pendingFiles.splice(index, 1);
                renderAttachments();
            });
            wrap.appendChild(remove);
            attachmentsEl.appendChild(wrap);
        });
    }

    function clearAttachments() {
        pendingFiles = [];
        if (fileInput) fileInput.value = '';
        renderAttachments();
    }

    function setupAttachments() {
        if (!attachBtn || !fileInput) return;
        attachBtn.addEventListener('click', function () {
            if (sending || !status.available) return;
            fileInput.click();
        });
        fileInput.addEventListener('change', function () { addImageFiles(fileInput.files); });
    }

    function updateControls() {
        var unavailable = !status.available;
        if (statusBadge) {
            statusBadge.textContent = status.available ? 'Ready' : 'Unavailable';
            statusBadge.className = status.available
                ? 'badge bg-success bg-opacity-10 text-success'
                : 'badge bg-secondary bg-opacity-10 text-secondary';
        }
        if (unavailableBox) {
            if (unavailable) {
                unavailableBox.textContent = status.reason || 'The AI assistant is not configured.';
                unavailableBox.classList.remove('d-none');
            } else {
                unavailableBox.classList.add('d-none');
            }
        }
        if (input) input.disabled = sending || unavailable;
        if (sendBtn) sendBtn.disabled = sending || unavailable;
        if (attachBtn) attachBtn.disabled = sending || unavailable;
        if (fileInput) fileInput.disabled = sending || unavailable;
        if (newBtn) newBtn.disabled = sending;
        if (deleteBtn) deleteBtn.disabled = sending;
        if (stopBtn) {
            stopBtn.classList.toggle('d-none', !sending);
            stopBtn.disabled = false;
        }
    }

    function setBusy(busy) {
        sending = busy;
        updateControls();
    }

    function refreshStatus() {
        return fetch('/gui/assistant/status', {
            method: 'GET',
            credentials: 'same-origin',
            headers: {'Accept': 'application/json'}
        }).then(function (res) {
            if (!res.ok) throw new Error('Could not check assistant status');
            return res.json();
        }).then(function (data) {
            status = data || {available: false, reason: 'AI assistant is not available'};
            updateControls();
            refreshUsage();
            return status;
        }).catch(function () {
            status = {available: false, reason: 'Could not check assistant availability.'};
            updateControls();
            return status;
        });
    }

    function resetConversation() {
        conversationId = null;
        historyLoaded = true;
        try { sessionStorage.removeItem(storageKey); } catch (e) { /* ignore */ }
        toolCards = new Map();
        clearAttachments();
        hideSlashMenu();
        addWelcome();
        refreshHistoryList();
    }

    function formatHistoryDate(value) {
        try {
            var date = new Date(value);
            if (isNaN(date.getTime())) return '';
            return date.toLocaleString();
        } catch (e) {
            return '';
        }
    }

    function refreshHistoryList() {
        if (!historyList) return Promise.resolve();
        return fetch('/gui/assistant/conversations', {
            method: 'GET',
            credentials: 'same-origin',
            headers: {'Accept': 'application/json'}
        }).then(function (res) {
            if (!res.ok) throw new Error('Could not load chat history');
            return res.json();
        }).then(function (data) {
            var conversations = (data && data.conversations) || [];
            historyList.textContent = '';
            if (!conversations.length) {
                var empty = document.createElement('div');
                empty.className = 'text-muted small p-3';
                empty.textContent = 'No saved conversations yet.';
                historyList.appendChild(empty);
                return;
            }
            conversations.forEach(function (conversation) {
                var button = document.createElement('button');
                button.type = 'button';
                button.className = 'list-group-item list-group-item-action assistant-history-item';
                if (conversation.id === conversationId) button.classList.add('active');
                var title = document.createElement('div');
                title.className = 'assistant-history-title';
                title.textContent = conversation.title || 'New chat';
                button.title = title.textContent;
                button.appendChild(title);
                var date = document.createElement('div');
                date.className = 'assistant-history-date';
                date.textContent = formatHistoryDate(conversation.updated_at);
                button.appendChild(date);
                button.addEventListener('click', function () {
                    openConversation(conversation.id);
                });
                historyList.appendChild(button);
            });
        }).catch(function () {
            historyList.textContent = '';
            var error = document.createElement('div');
            error.className = 'text-muted small p-3';
            error.textContent = 'Could not load chat history.';
            historyList.appendChild(error);
        });
    }

    function renderConversation(data) {
        messagesEl.textContent = '';
        toolCards = new Map();
        (data.messages || []).forEach(function (message) {
            if (message.role === 'user') {
                addUserBubble(message.content || '');
                return;
            }
            var state = addAssistantBubble();
            state.raw = message.content || '';
            var calls = message.tool_calls || [];
            for (var i = 0; i < calls.length; i++) {
                ensureToolCard(state, calls[i].id, calls[i].name, calls[i].status === 'done' ? 'done' : (calls[i].status === 'error' ? 'failed' : ''));
                if (calls[i].status) markToolCard(calls[i].id, calls[i].name, calls[i].status === 'done');
            }
            if (message.content_html) {
                state.answer.innerHTML = message.content_html;
            } else {
                state.answer.textContent = state.raw;
            }
        });
        if (!messagesEl.children.length) addWelcome();
        scrollMessages();
    }

    function openConversation(id) {
        if (sending) return;
        showError('');
        fetch('/gui/assistant/conversations/' + encodeURIComponent(id), {
            method: 'GET',
            credentials: 'same-origin',
            headers: {'Accept': 'application/json'}
        }).then(function (res) {
            if (res.status === 404) {
                if (id === conversationId) {
                    conversationId = null;
                    try { sessionStorage.removeItem(storageKey); } catch (e) { /* ignore */ }
                }
                return null;
            }
            if (!res.ok) throw new Error('Could not load conversation');
            return res.json();
        }).then(function (data) {
            if (!data) {
                refreshHistoryList();
                return;
            }
            conversationId = data.id;
            historyLoaded = true;
            try { sessionStorage.setItem(storageKey, conversationId); } catch (e) { /* ignore */ }
            renderConversation(data);
            if (historyPanel) historyPanel.classList.add('d-none');
            if (historyToggle) historyToggle.setAttribute('aria-expanded', 'false');
            refreshHistoryList();
            if (input) input.focus();
        }).catch(function (err) {
            showError(err && err.message ? err.message : 'Could not load conversation');
        });
    }

    function ensureConversation() {
        if (conversationId) return Promise.resolve(conversationId);
        return fetch('/gui/assistant/conversations', {
            method: 'POST',
            credentials: 'same-origin',
            headers: {
                'Accept': 'application/json',
                'X-CSRF-Token': csrfToken()
            }
        }).then(function (res) {
            if (!res.ok) {
                return res.json().catch(function () { return {}; }).then(function (body) {
                    throw new Error(body.error || 'Could not start a conversation');
                });
            }
            return res.json();
        }).then(function (data) {
            if (!data || !data.id) throw new Error('Conversation response had no id');
            conversationId = data.id;
            try { sessionStorage.setItem(storageKey, conversationId); } catch (e) { /* ignore */ }
            return conversationId;
        });
    }

    function handleStreamEvent(ev, state) {
        if (!ev || !ev.type) return;
        if (ev.type === 'delta') {
            state.raw += ev.text || '';
            state.answer.textContent = state.raw;
            scrollMessages();
        } else if (ev.type === 'tool_call') {
            ensureToolCard(state, ev.tool_call_id, ev.tool_name, 'running…');
            scrollMessages();
        } else if (ev.type === 'tool_result') {
            markToolCard(ev.tool_call_id, ev.tool_name, !!ev.ok);
        } else if (ev.type === 'action_proposal') {
            renderActionCard(ev.action);
        } else if (ev.type === 'warning') {
            if (usageEl && ev.text) {
                usageEl.textContent = ev.text;
                usageEl.classList.remove('d-none');
            }
        } else if (ev.type === 'done') {
            if (ev.content_html !== undefined && ev.content_html !== null) {
                state.answer.innerHTML = ev.content_html;
            } else if (state.raw) {
                state.answer.textContent = state.raw;
            }
            if (ev.cancelled) {
                var note = document.createElement('div');
                note.className = 'text-muted small mt-1';
                note.textContent = 'Stopped.';
                state.answer.appendChild(note);
            }
            state.finished = true;
            stopRequested = false;
            if (stopTimer) { clearTimeout(stopTimer); stopTimer = null; }
            setBusy(false);
            scrollMessages();
            refreshUsage();
        } else if (ev.type === 'error') {
            var message = ev.error || 'Assistant request failed';
            if (!state.raw) state.answer.textContent = message;
            showError(message);
            state.failed = true;
            stopRequested = false;
            if (stopTimer) { clearTimeout(stopTimer); stopTimer = null; }
            setBusy(false);
        }
    }

    function processSSEChunk(chunk, state) {
        var lines = chunk.split(/\r?\n/);
        var data = [];
        for (var i = 0; i < lines.length; i++) {
            if (lines[i].indexOf('data:') === 0) {
                data.push(lines[i].slice(5).replace(/^ /, ''));
            }
        }
        if (!data.length) return;
        var payload = data.join('\n');
        try {
            handleStreamEvent(JSON.parse(payload), state);
        } catch (e) {
            // Ignore malformed event frames; the stream continues.
        }
    }

    function stopAssistant() {
        if (!sending || !conversationId) return;
        stopRequested = true;
        if (stopBtn) stopBtn.disabled = true;
        fetch('/gui/assistant/conversations/' + encodeURIComponent(conversationId) + '/cancel', {
            method: 'POST',
            credentials: 'same-origin',
            headers: {'X-CSRF-Token': csrfToken(), 'Accept': 'application/json'}
        }).catch(function () { /* fall back to abort below */ });
        if (stopTimer) clearTimeout(stopTimer);
        stopTimer = setTimeout(function () {
            if (sending && abortController) abortController.abort();
        }, 4000);
    }

    function sendMessage() {
        if (sending || !status.available) return;
        var text = (input.value || '').trim();
        if (text.charAt(0) === '/' && commandMenu && !commandMenu.classList.contains('d-none') &&
            !/^\/[a-z]+$/i.test(text)) {
            // Clicking Send while a partial /command is shown completes it first.
            completeFirstSlashCommand();
            return;
        }
        hideSlashMenu();
        if (handleSlashCommand(text)) return;
        var files = pendingFiles.slice();
        if (!text && !files.length) return;
        showError('');
        input.value = '';
        addUserBubble(text || 'Attached image');
        var state = addAssistantBubble();
        state.raw = '';
        state.finished = false;
        state.failed = false;
        toolCards = new Map();
        setBusy(true);
        stopRequested = false;

        ensureConversation().then(function (id) {
            abortController = new AbortController();
            var pageContent = document.getElementById('page-content');
            var page = {
                path: window.location.pathname,
                page: pageContent ? (pageContent.getAttribute('data-active-page') || '') : '',
                app_id: new URLSearchParams(window.location.search).get('app_id') || ''
            };
            if (files.length) {
                var formData = new FormData();
                formData.append('message', text);
                formData.append('page', JSON.stringify(page));
                files.forEach(function (file) { formData.append('images', file, file.name || 'image'); });
                return fetch('/gui/assistant/conversations/' + encodeURIComponent(id) + '/messages', {
                    method: 'POST',
                    credentials: 'same-origin',
                    signal: abortController.signal,
                    headers: {
                        'Accept': 'text/event-stream',
                        'X-CSRF-Token': csrfToken()
                    },
                    body: formData
                });
            }
            return fetch('/gui/assistant/conversations/' + encodeURIComponent(id) + '/messages', {
                method: 'POST',
                credentials: 'same-origin',
                signal: abortController.signal,
                headers: {
                    'Content-Type': 'application/json',
                    'Accept': 'text/event-stream',
                    'X-CSRF-Token': csrfToken()
                },
                body: JSON.stringify({message: text, page: page})
            });
        }).then(function (res) {
            if (res.ok) clearAttachments();
            if (!res.ok) {
                return res.json().catch(function () { return {}; }).then(function (body) {
                    throw new Error(body.error || ('Assistant request failed (' + res.status + ')'));
                });
            }
            if (!res.body || !res.body.getReader) {
                throw new Error('Streaming is not supported by this browser');
            }
            var reader = res.body.getReader();
            var decoder = new TextDecoder();
            var buffer = '';

            function pump() {
                return reader.read().then(function (result) {
                    if (result.done) {
                        buffer += decoder.decode();
                        if (buffer.trim()) processSSEChunk(buffer, state);
                        if (!state.finished && !state.failed) {
                            if (state.raw) state.answer.textContent = state.raw;
                            showError('The assistant stream ended unexpectedly.');
                            setBusy(false);
                        }
                        return;
                    }
                    buffer += decoder.decode(result.value, {stream: true});
                    var index;
                    while ((index = buffer.indexOf('\n\n')) !== -1) {
                        var chunk = buffer.slice(0, index);
                        buffer = buffer.slice(index + 2);
                        processSSEChunk(chunk, state);
                    }
                    if (state.finished || state.failed) return;
                    return pump();
                });
            }
            return pump();
        }).catch(function (err) {
            if (err && err.name === 'AbortError') {
                if (!state.raw) state.answer.textContent = 'Stopped.';
                else if (stopRequested) {
                    var note = document.createElement('div');
                    note.className = 'text-muted small mt-1';
                    note.textContent = 'Stopped.';
                    state.answer.appendChild(note);
                }
                setBusy(false);
                return;
            }
            showError(err && err.message ? err.message : 'Assistant request failed.');
            if (!state.raw) state.answer.textContent = 'Assistant request failed.';
            setBusy(false);
        }).finally(function () {
            if (stopTimer) { clearTimeout(stopTimer); stopTimer = null; }
            abortController = null;
            stopRequested = false;
            refreshHistoryList();
        });
    }

    function loadStoredConversation() {
        var stored = null;
        try { stored = sessionStorage.getItem(storageKey); } catch (e) { stored = null; }
        if (!stored) {
            if (!messagesEl.children.length) addWelcome();
            return Promise.resolve();
        }
        return fetch('/gui/assistant/conversations/' + encodeURIComponent(stored), {
            method: 'GET',
            credentials: 'same-origin',
            headers: {'Accept': 'application/json'}
        }).then(function (res) {
            if (res.status === 404) {
                conversationId = null;
                try { sessionStorage.removeItem(storageKey); } catch (e) { /* ignore */ }
                addWelcome();
                return null;
            }
            if (!res.ok) throw new Error('Could not load conversation');
            return res.json();
        }).then(function (data) {
            if (!data) return;
            conversationId = data.id;
            renderConversation(data);
            refreshHistoryList();
        }).catch(function () {
            addWelcome();
        });
    }

    function deleteConversation() {
        if (sending) return;
        var action = conversationId ? fetch('/gui/assistant/conversations/' + encodeURIComponent(conversationId), {
            method: 'DELETE',
            credentials: 'same-origin',
            headers: {'X-CSRF-Token': csrfToken(), 'Accept': 'application/json'}
        }) : Promise.resolve();
        action.then(function (res) {
            if (res && !res.ok && res.status !== 404) {
                throw new Error('Could not delete the conversation');
            }
            resetConversation();
            showError('');
            if (input) input.focus();
        }).catch(function (err) {
            showError(err.message || 'Could not delete the conversation');
        });
    }

    if (form) {
        form.addEventListener('submit', function (event) {
            event.preventDefault();
            sendMessage();
        });
    }
    if (input) {
        input.addEventListener('input', updateSlashMenu);
        input.addEventListener('keydown', function (event) {
            if (event.key === 'Tab' && commandMenu && !commandMenu.classList.contains('d-none')) {
                event.preventDefault();
                completeFirstSlashCommand();
                return;
            }
            if (event.key === 'Escape' && commandMenu && !commandMenu.classList.contains('d-none')) {
                hideSlashMenu();
                return;
            }
            if (event.key === 'Enter' && !event.shiftKey) {
                var current = (input.value || '').trim();
                if (commandMenu && !commandMenu.classList.contains('d-none') &&
                    current.charAt(0) === '/' && !/^\/[a-z]+$/i.test(current)) {
                    event.preventDefault();
                    completeFirstSlashCommand();
                    return;
                }
                event.preventDefault();
                sendMessage();
            }
        });
    }
    if (stopBtn) stopBtn.addEventListener('click', stopAssistant);
    if (historyToggle) historyToggle.addEventListener('click', function () {
        if (!historyPanel) return;
        var showing = historyPanel.classList.contains('d-none');
        historyPanel.classList.toggle('d-none', !showing);
        historyToggle.setAttribute('aria-expanded', showing ? 'true' : 'false');
        if (showing) refreshHistoryList();
    });
    if (newBtn) newBtn.addEventListener('click', function () {
        if (sending) return;
        showError('');
        resetConversation();
        if (input) input.focus();
    });
    if (deleteBtn) deleteBtn.addEventListener('click', deleteConversation);

    if (panel) {
        panel.addEventListener('shown.bs.offcanvas', function () {
            refreshStatus().then(function () {
                if (!historyLoaded) {
                    historyLoaded = true;
                    loadStoredConversation();
                }
            });
            refreshHistoryList();
            if (!messagesEl.children.length) addWelcome();
        });
    }
    setupPanelResize();
    setupAttachments();
    refreshStatus();
    addWelcome();
})();
