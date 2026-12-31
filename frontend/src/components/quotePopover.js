import { cleanTagDisplay, normalizeTagName } from '../textAnchor.js';
import { normalizeLookupText } from './wordMeaningLogic.js';

const ROLE_META = {
    yellow: { icon: '🟡', label: 'Цитата', title: 'Цитата / Контекст' },
    green: { icon: '🟢', label: 'Факт/За', title: 'Факт / Аргумент «За»' },
    red: { icon: '🔴', label: 'Спорно', title: 'Спорно / «Против»' },
};

export function createQuotePopover(containerEl, {
    getAvailableTags,
    onSubmitQuote,
    onUpdateQuote,
    onDeleteQuote,
    onSubmitTagAnchor,
    onCopyText,
    onLookupWord,
    onClose,
}) {
    const el = document.createElement('div');
    el.className = 'quote-popover';
    el.hidden = true;
    el.addEventListener('click', (e) => e.stopPropagation());
    containerEl.appendChild(el);

    let mode = 'closed'; // 'closed' | 'reason' | 'tag' | 'quote' | 'inspect' | 'edit'
    let anchorRect = null;
    let draft = null;
    let inspectedAnn = null;
    let selectedRole = 'yellow';
    let selectedTags = [];
    let tagInputValue = '';
    let commentOpen = false;
    let commentText = '';
    let contextOpen = false;
    let confirmDelete = false;
    let submitting = false;

    function resetState() {
        mode = 'closed';
        anchorRect = null;
        draft = null;
        inspectedAnn = null;
        selectedRole = 'yellow';
        selectedTags = [];
        tagInputValue = '';
        commentOpen = false;
        commentText = '';
        contextOpen = false;
        confirmDelete = false;
        submitting = false;
        el.hidden = true;
        el.innerHTML = '';
    }

    function close(notify = true) {
        if (mode === 'closed') return;
        resetState();
        if (notify && typeof onClose === 'function') {
            onClose();
        }
    }

    function openForSelection(selectionPayload) {
        if (!selectionPayload || !selectionPayload.text) return;
        draft = selectionPayload;
        inspectedAnn = null;
        anchorRect = selectionPayload.clientRect;
        mode = 'reason';
        selectedRole = 'yellow';
        selectedTags = [];
        tagInputValue = '';
        commentOpen = false;
        commentText = '';
        contextOpen = false;
        confirmDelete = false;
        submitting = false;
        el.hidden = false;
        render();
    }

    function openForAnnotation(ann, clientX, clientY) {
        if (!ann) return;
        draft = null;
        inspectedAnn = ann;
        anchorRect = {
            left: clientX - 10,
            top: clientY - 12,
            right: clientX + 10,
            bottom: clientY + 12,
            width: 20,
            height: 24,
        };
        mode = 'inspect';
        contextOpen = false;
        confirmDelete = false;
        submitting = false;
        if (ann.kind === 'quote' && ann.item) {
            selectedRole = ann.item.role || 'yellow';
            selectedTags = (ann.item.tags || []).map((t) => t.name).filter(Boolean);
            commentText = ann.item.comment || '';
            commentOpen = Boolean(commentText);
        }
        el.hidden = false;
        render();
    }

    function isOpen() {
        return mode !== 'closed' && !el.hidden;
    }

    function contains(target) {
        return el.contains(target);
    }

    function reposition() {
        if (el.hidden || !anchorRect) return;
        const cRect = containerEl.getBoundingClientRect();
        const popW = el.offsetWidth || 350;
        const popH = el.offsetHeight || 160;
        const margin = 10;

        const targetCenterX = (anchorRect.left + anchorRect.right) * 0.5 - cRect.left;
        let left = targetCenterX - popW * 0.5;
        left = Math.max(margin, Math.min(cRect.width - popW - margin, left));

        const spaceAbove = anchorRect.top - cRect.top;
        const spaceBelow = cRect.bottom - anchorRect.bottom;

        let top;
        if (spaceBelow >= popH + 14 || spaceBelow >= spaceAbove) {
            top = anchorRect.bottom - cRect.top + 8;
        } else {
            top = anchorRect.top - cRect.top - popH - 8;
        }
        top = Math.max(margin, Math.min(cRect.height - popH - margin, top));

        el.style.left = `${Math.round(left)}px`;
        el.style.top = `${Math.round(top)}px`;
    }

    function addTag(raw) {
        const display = cleanTagDisplay(raw);
        const norm = normalizeTagName(display);
        if (!norm) return false;
        const exists = selectedTags.some((t) => normalizeTagName(t) === norm);
        if (!exists) {
            // Prefer canonical display casing if tag already exists in library
            const all = (typeof getAvailableTags === 'function' ? getAvailableTags() : []) || [];
            const match = all.find((t) => t.normalizedName === norm);
            selectedTags.push(match ? match.name : display);
        }
        tagInputValue = '';
        return true;
    }

    function removeTag(idx) {
        selectedTags.splice(idx, 1);
    }

    function renderReasonStep() {
        el.className = 'quote-popover quote-popover--bar';
        const lookupInfo = normalizeLookupText(draft?.text);
        const canLookup = lookupInfo.valid && typeof onLookupWord === 'function';
        el.innerHTML = `
            <div class="qp-bar" role="toolbar" aria-label="Действия с выделением">
                <button type="button" class="qp-reason-btn qp-reason-btn--yellow" data-pick-role="yellow" title="Цитата / Контекст">🟡 Цитата</button>
                <button type="button" class="qp-reason-btn qp-reason-btn--green" data-pick-role="green" title="Факт / Аргумент «За»">🟢 Факт/За</button>
                <button type="button" class="qp-reason-btn qp-reason-btn--red" data-pick-role="red" title="Спорно / «Против»">🔴 Спорно</button>
                <span class="qp-sep"></span>
                <button type="button" class="qp-reason-btn qp-reason-btn--tag" data-pick-tag="1" title="Превратить выделение в тег-якорь">🏷️ В тег</button>
                ${
                    canLookup
                        ? '<button type="button" class="qp-reason-btn qp-reason-btn--lookup" data-pick-lookup="1" title="Узнать значение в русской Википедии">📖 Значение</button>'
                        : ''
                }
                <button type="button" class="qp-reason-btn qp-reason-btn--copy" data-pick-copy="1" title="Скопировать текст">📋 Копировать</button>
            </div>
        `;

        el.querySelectorAll('[data-pick-role]').forEach((btn) => {
            btn.addEventListener('click', () => {
                selectedRole = btn.dataset.pickRole;
                mode = 'quote';
                render();
                setTimeout(() => el.querySelector('#qp-tag-input')?.focus(), 10);
            });
        });

        el.querySelector('[data-pick-tag]')?.addEventListener('click', () => {
            mode = 'tag';
            tagInputValue = cleanTagDisplay(draft?.text || '');
            render();
            setTimeout(() => {
                const inp = el.querySelector('#qp-anchor-tag-input');
                if (inp) {
                    inp.focus();
                    inp.select();
                }
            }, 10);
        });

        el.querySelector('[data-pick-lookup]')?.addEventListener('click', () => {
            const payload = draft ? { ...draft } : null;
            close(false);
            if (typeof onLookupWord === 'function' && payload?.text) {
                onLookupWord(payload);
            }
        });

        el.querySelector('[data-pick-copy]')?.addEventListener('click', () => {
            if (typeof onCopyText === 'function' && draft?.text) {
                onCopyText(draft.text);
            }
            close(true);
        });
    }

    function renderTagAnchorStep() {
        el.className = 'quote-popover quote-popover--card';
        const allTags = (typeof getAvailableTags === 'function' ? getAvailableTags() : []) || [];
        const norm = normalizeTagName(tagInputValue);
        const existing = norm ? allTags.find((t) => t.normalizedName === norm) : null;
        const excerpt = String(draft?.text || '').trim();
        const shortExcerpt = excerpt.length > 76 ? `${excerpt.slice(0, 76)}…` : excerpt;

        el.innerHTML = `
            <div class="qp-header">
                <button type="button" class="qp-back-btn" id="qp-back-btn" title="Назад">←</button>
                <span class="qp-title">🏷️ Новый тег-якорь</span>
                <button type="button" class="qp-close-btn" id="qp-close-btn" title="Закрыть">✕</button>
            </div>
            <div class="qp-excerpt">«${escapeHtml(shortExcerpt)}»</div>
            <div class="qp-field">
                <label class="qp-label" for="qp-anchor-tag-input">Название тега</label>
                <input type="text" id="qp-anchor-tag-input" class="qp-input" value="${escapeAttr(tagInputValue)}" placeholder="Например: агорафобия" />
                <div class="qp-norm-hint" id="qp-norm-hint">
                    ${norm ? `Нормализованный тег: <strong>#${escapeHtml(norm)}</strong>${existing ? ' · уже есть (привяжет якорь сюда)' : ''}` : 'Введите слово или короткую фразу'}
                </div>
            </div>
            <div class="qp-footer">
                <button type="button" class="qp-btn" id="qp-cancel-btn">Отмена</button>
                <button type="button" class="qp-btn qp-btn--primary" id="qp-submit-tag-btn" ${!norm || submitting ? 'disabled' : ''}>Отправить</button>
            </div>
        `;

        const inp = el.querySelector('#qp-anchor-tag-input');
        const hintEl = el.querySelector('#qp-norm-hint');
        const submitBtn = el.querySelector('#qp-submit-tag-btn');

        const submitTag = async () => {
            const cleaned = cleanTagDisplay(inp.value);
            const normalized = normalizeTagName(cleaned);
            if (!normalized || submitting) return;
            submitting = true;
            submitBtn.disabled = true;
            try {
                await onSubmitTagAnchor({ name: cleaned, excerpt });
                close(true);
            } catch (_) {
                submitting = false;
                submitBtn.disabled = false;
            }
        };

        inp.addEventListener('input', () => {
            tagInputValue = inp.value;
            const n = normalizeTagName(tagInputValue);
            const ex = n ? allTags.find((t) => t.normalizedName === n) : null;
            hintEl.innerHTML = n
                ? `Нормализованный тег: <strong>#${escapeHtml(n)}</strong>${ex ? ' · уже есть (привяжет якорь сюда)' : ''}`
                : 'Введите слово или короткую фразу';
            submitBtn.disabled = !n || submitting;
        });

        inp.addEventListener('keydown', (e) => {
            if (e.key === 'Enter') {
                e.preventDefault();
                submitTag();
            } else if (e.key === 'Escape') {
                e.preventDefault();
                close(true);
            }
        });

        el.querySelector('#qp-back-btn').addEventListener('click', () => {
            mode = 'reason';
            render();
        });
        el.querySelector('#qp-close-btn').addEventListener('click', () => close(true));
        el.querySelector('#qp-cancel-btn').addEventListener('click', () => close(true));
        submitBtn.addEventListener('click', submitTag);
    }

    function renderQuoteFormStep(isEdit = false) {
        el.className = 'quote-popover quote-popover--card';
        const allTags = (typeof getAvailableTags === 'function' ? getAvailableTags() : []) || [];
        const selectedNorms = new Set(selectedTags.map((t) => normalizeTagName(t)));

        const textPreview = isEdit ? (inspectedAnn?.item?.text || '') : (draft?.text || '');
        const shortText = textPreview.length > 115 ? `${textPreview.slice(0, 115)}…` : textPreview;

        const queryNorm = normalizeTagName(tagInputValue);
        const suggestions = allTags
            .filter((t) => !selectedNorms.has(t.normalizedName))
            .filter((t) => !queryNorm || t.normalizedName.includes(queryNorm))
            .slice(0, 8);

        const canCreateFromInput = Boolean(queryNorm && !selectedNorms.has(queryNorm) && !allTags.some((t) => t.normalizedName === queryNorm));
        const canSubmit = selectedTags.length > 0 && !submitting;

        el.innerHTML = `
            <div class="qp-header">
                ${isEdit ? `<button type="button" class="qp-back-btn" id="qp-back-btn" title="К просмотру">←</button>` : `<button type="button" class="qp-back-btn" id="qp-back-btn" title="Назад">←</button>`}
                <div class="qp-role-pills" role="group" aria-label="Тип цитаты">
                    ${Object.entries(ROLE_META)
                        .map(
                            ([r, info]) => `
                        <button type="button" class="qp-role-pill ${selectedRole === r ? 'qp-role-pill--active' : ''}" data-set-role="${r}" title="${escapeAttr(info.title)}">
                            ${info.icon} ${info.label}
                        </button>`
                        )
                        .join('')}
                </div>
                <button type="button" class="qp-close-btn" id="qp-close-btn" title="Закрыть">✕</button>
            </div>
            <div class="qp-excerpt">«${escapeHtml(shortText)}»</div>
            <div class="qp-field">
                <div class="qp-label-row">
                    <span class="qp-label">Теги (обязательно)</span>
                    <span class="qp-req-badge ${selectedTags.length > 0 ? 'qp-req-badge--ok' : ''}">
                        ${selectedTags.length > 0 ? `выбрано: ${selectedTags.length}` : 'нужен минимум 1'}
                    </span>
                </div>
                ${
                    selectedTags.length > 0
                        ? `<div class="qp-chips" id="qp-selected-chips">
                            ${selectedTags
                                .map(
                                    (t, idx) => `
                                <span class="qp-chip qp-chip--selected">
                                    #${escapeHtml(t)}
                                    <button type="button" class="qp-chip-rm" data-rm-tag="${idx}" title="Убрать тег">×</button>
                                </span>`
                                )
                                .join('')}
                           </div>`
                        : ''
                }
                <div class="qp-tag-input-row">
                    <input type="text" id="qp-tag-input" class="qp-input" value="${escapeAttr(tagInputValue)}" placeholder="Введите тег и нажмите Enter…" autocomplete="off" />
                    <button type="button" class="qp-btn qp-btn--small" id="qp-add-tag-btn" ${!queryNorm ? 'disabled' : ''}>+</button>
                </div>
                <div class="qp-suggestions" id="qp-suggestions">
                    ${
                        canCreateFromInput
                            ? `<button type="button" class="qp-chip qp-chip--create" data-pick-tag-name="${escapeAttr(cleanTagDisplay(tagInputValue))}">+ Создать #${escapeHtml(cleanTagDisplay(tagInputValue))}</button>`
                            : ''
                    }
                    ${suggestions
                        .map(
                            (t) => `
                        <button type="button" class="qp-chip qp-chip--suggest" data-pick-tag-name="${escapeAttr(t.name)}" title="Цитат: ${t.quoteCount || 0}">
                            #${escapeHtml(t.name)}
                        </button>`
                        )
                        .join('')}
                </div>
            </div>
            <div class="qp-comment-wrap">
                ${
                    commentOpen
                        ? `<textarea id="qp-comment-input" class="qp-textarea" rows="2" placeholder="Комментарий или диктовка (Win+H)...">${escapeHtml(commentText)}</textarea>`
                        : `<button type="button" class="qp-toggle-comment" id="qp-open-comment-btn">💬 Добавить комментарий (поддерживается Win+H)</button>`
                }
            </div>
            <div class="qp-footer">
                <button type="button" class="qp-btn" id="qp-cancel-btn">Отмена</button>
                <button type="button" class="qp-btn qp-btn--primary" id="qp-submit-quote-btn" ${canSubmit ? '' : 'disabled'}>
                    ${isEdit ? 'Сохранить' : 'Отправить'}
                </button>
            </div>
        `;

        el.querySelectorAll('[data-set-role]').forEach((btn) => {
            btn.addEventListener('click', () => {
                selectedRole = btn.dataset.setRole;
                render();
            });
        });

        el.querySelectorAll('[data-rm-tag]').forEach((btn) => {
            btn.addEventListener('click', () => {
                removeTag(Number(btn.dataset.rmTag));
                render();
            });
        });

        el.querySelectorAll('[data-pick-tag-name]').forEach((btn) => {
            btn.addEventListener('click', () => {
                addTag(btn.dataset.pickTagName);
                render();
                setTimeout(() => el.querySelector('#qp-tag-input')?.focus(), 10);
            });
        });

        const tagInp = el.querySelector('#qp-tag-input');
        const addBtn = el.querySelector('#qp-add-tag-btn');
        const submitBtn = el.querySelector('#qp-submit-quote-btn');

        const refreshSuggestionsOnly = () => {
            tagInputValue = tagInp.value;
            const qn = normalizeTagName(tagInputValue);
            addBtn.disabled = !qn;
            const suggBox = el.querySelector('#qp-suggestions');
            const filtered = allTags
                .filter((t) => !selectedNorms.has(t.normalizedName))
                .filter((t) => !qn || t.normalizedName.includes(qn))
                .slice(0, 8);
            const canCreate = Boolean(qn && !selectedNorms.has(qn) && !allTags.some((t) => t.normalizedName === qn));
            suggBox.innerHTML = `
                ${canCreate ? `<button type="button" class="qp-chip qp-chip--create" data-pick-tag-name="${escapeAttr(cleanTagDisplay(tagInputValue))}">+ Создать #${escapeHtml(cleanTagDisplay(tagInputValue))}</button>` : ''}
                ${filtered
                    .map(
                        (t) => `
                    <button type="button" class="qp-chip qp-chip--suggest" data-pick-tag-name="${escapeAttr(t.name)}" title="Цитат: ${t.quoteCount || 0}">
                        #${escapeHtml(t.name)}
                    </button>`
                    )
                    .join('')}
            `;
            suggBox.querySelectorAll('[data-pick-tag-name]').forEach((b) => {
                b.addEventListener('click', () => {
                    addTag(b.dataset.pickTagName);
                    render();
                    setTimeout(() => el.querySelector('#qp-tag-input')?.focus(), 10);
                });
            });
            reposition();
        };

        tagInp.addEventListener('input', refreshSuggestionsOnly);
        tagInp.addEventListener('keydown', (e) => {
            if (e.key === 'Enter' || e.key === ',') {
                e.preventDefault();
                if (addTag(tagInp.value)) {
                    render();
                    setTimeout(() => el.querySelector('#qp-tag-input')?.focus(), 10);
                }
            } else if (e.key === 'Escape') {
                e.preventDefault();
                close(true);
            }
        });

        addBtn.addEventListener('click', () => {
            if (addTag(tagInp.value)) {
                render();
                setTimeout(() => el.querySelector('#qp-tag-input')?.focus(), 10);
            }
        });

        const openCommentBtn = el.querySelector('#qp-open-comment-btn');
        if (openCommentBtn) {
            openCommentBtn.addEventListener('click', () => {
                commentOpen = true;
                render();
                setTimeout(() => el.querySelector('#qp-comment-input')?.focus(), 10);
            });
        }

        const commentInp = el.querySelector('#qp-comment-input');
        if (commentInp) {
            commentInp.addEventListener('input', () => {
                commentText = commentInp.value;
            });
            commentInp.addEventListener('keydown', (e) => {
                if ((e.ctrlKey || e.metaKey) && e.key === 'Enter' && selectedTags.length > 0) {
                    e.preventDefault();
                    doSubmit();
                } else if (e.key === 'Escape') {
                    e.preventDefault();
                    close(true);
                }
            });
        }

        const doSubmit = async () => {
            if (selectedTags.length === 0 || submitting) return;
            submitting = true;
            submitBtn.disabled = true;
            try {
                if (isEdit && inspectedAnn?.item) {
                    await onUpdateQuote({
                        id: inspectedAnn.item.id,
                        role: selectedRole,
                        comment: commentText.trim(),
                        status: inspectedAnn.item.status || 'inbox',
                        tags: selectedTags.slice(),
                    });
                } else {
                    await onSubmitQuote({
                        role: selectedRole,
                        tags: selectedTags.slice(),
                        comment: commentText.trim(),
                    });
                }
                close(true);
            } catch (_) {
                submitting = false;
                submitBtn.disabled = selectedTags.length === 0;
            }
        };

        el.querySelector('#qp-back-btn').addEventListener('click', () => {
            mode = isEdit ? 'inspect' : 'reason';
            render();
        });
        el.querySelector('#qp-close-btn').addEventListener('click', () => close(true));
        el.querySelector('#qp-cancel-btn').addEventListener('click', () => close(true));
        submitBtn.addEventListener('click', doSubmit);
    }

    function renderInspectStep() {
        el.className = 'quote-popover quote-popover--card';
        if (!inspectedAnn) {
            close(false);
            return;
        }

        if (inspectedAnn.kind === 'tag_anchor') {
            const t = inspectedAnn.item || {};
            el.innerHTML = `
                <div class="qp-header">
                    <span class="qp-title">🏷️ Тег-якорь #${escapeHtml(t.name || '')}</span>
                    <button type="button" class="qp-close-btn" id="qp-close-btn" title="Закрыть">✕</button>
                </div>
                ${t.anchorExcerpt ? `<div class="qp-excerpt">«${escapeHtml(t.anchorExcerpt)}»</div>` : ''}
                <div class="qp-meta-note">Связанных цитат: ${Number(t.quoteCount || 0)}</div>
                <div class="qp-footer">
                    <button type="button" class="qp-btn qp-btn--primary" id="qp-ok-btn">Закрыть</button>
                </div>
            `;
            el.querySelector('#qp-close-btn').addEventListener('click', () => close(true));
            el.querySelector('#qp-ok-btn').addEventListener('click', () => close(true));
            return;
        }

        const q = inspectedAnn.item || {};
        const roleInfo = ROLE_META[q.role] || ROLE_META.yellow;
        const hasContext = Boolean(q.contextBefore || q.contextAfter);

        el.innerHTML = `
            <div class="qp-header">
                <span class="qp-title">${roleInfo.icon} ${roleInfo.title}</span>
                <button type="button" class="qp-close-btn" id="qp-close-btn" title="Закрыть">✕</button>
            </div>
            <div class="qp-excerpt qp-excerpt--full">«${escapeHtml(q.text || '')}»</div>
            ${
                hasContext
                    ? contextOpen
                        ? `<div class="qp-context-box">
                            ${q.contextBefore ? `<div><span class="qp-ctx-lbl">До:</span> ${escapeHtml(q.contextBefore)}</div>` : ''}
                            ${q.contextAfter ? `<div><span class="qp-ctx-lbl">После:</span> ${escapeHtml(q.contextAfter)}</div>` : ''}
                           </div>`
                        : `<button type="button" class="qp-toggle-comment" id="qp-ctx-toggle">👁 Показать контекст (до / после)</button>`
                    : ''
            }
            ${
                q.tags && q.tags.length > 0
                    ? `<div class="qp-chips">${q.tags.map((t) => `<span class="qp-chip qp-chip--selected">#${escapeHtml(t.name)}</span>`).join('')}</div>`
                    : ''
            }
            ${q.comment ? `<div class="qp-comment-view">${escapeHtml(q.comment)}</div>` : ''}
            <div class="qp-footer">
                ${
                    confirmDelete
                        ? `<button type="button" class="qp-btn" id="qp-cancel-del-btn">Нет</button>
                           <button type="button" class="qp-btn qp-btn--danger" id="qp-confirm-del-btn">Точно удалить?</button>`
                        : `<button type="button" class="qp-btn qp-btn--danger" id="qp-del-btn" title="Удалить цитату">🗑️</button>
                           <button type="button" class="qp-btn" id="qp-edit-btn">✏️ Изменить</button>`
                }
            </div>
        `;

        el.querySelector('#qp-close-btn').addEventListener('click', () => close(true));
        el.querySelector('#qp-ctx-toggle')?.addEventListener('click', () => {
            contextOpen = true;
            render();
        });
        el.querySelector('#qp-edit-btn')?.addEventListener('click', () => {
            mode = 'edit';
            render();
            setTimeout(() => el.querySelector('#qp-tag-input')?.focus(), 10);
        });
        el.querySelector('#qp-del-btn')?.addEventListener('click', () => {
            confirmDelete = true;
            render();
        });
        el.querySelector('#qp-cancel-del-btn')?.addEventListener('click', () => {
            confirmDelete = false;
            render();
        });
        el.querySelector('#qp-confirm-del-btn')?.addEventListener('click', async () => {
            if (submitting || !q.id) return;
            submitting = true;
            try {
                await onDeleteQuote(q.id);
                close(true);
            } catch (_) {
                submitting = false;
            }
        });
    }

    function render() {
        if (mode === 'reason') renderReasonStep();
        else if (mode === 'tag') renderTagAnchorStep();
        else if (mode === 'quote') renderQuoteFormStep(false);
        else if (mode === 'edit') renderQuoteFormStep(true);
        else if (mode === 'inspect') renderInspectStep();
        requestAnimationFrame(reposition);
    }

    function destroy() {
        resetState();
        if (el.parentNode) {
            el.parentNode.removeChild(el);
        }
    }

    return {
        el,
        openForSelection,
        openForAnnotation,
        close,
        isOpen,
        contains,
        destroy,
    };
}

function escapeHtml(str) {
    return String(str || '')
        .replace(/&/g, '&amp;')
        .replace(/</g, '&lt;')
        .replace(/>/g, '&gt;')
        .replace(/"/g, '&quot;');
}

function escapeAttr(str) {
    return escapeHtml(str).replace(/'/g, '&#39;');
}
