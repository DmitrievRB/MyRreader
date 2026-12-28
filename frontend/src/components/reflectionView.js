import { api } from '../api.js';
import { state } from '../state.js';
import {
    describeReflectionButton,
    formatMatrixRowVisuals,
    buildClusterNoteDraft,
    buildAxisNoteDraft,
} from './reflectionLogic.js';

function escHtml(str) {
    return String(str || '')
        .replace(/&/g, '&amp;')
        .replace(/</g, '&lt;')
        .replace(/>/g, '&gt;')
        .replace(/"/g, '&quot;');
}

function escAttr(str) {
    return escHtml(str).replace(/'/g, '&#39;');
}

import {
    applyReflectionWorkspaceData,
    renderReflectionToolbarButton,
    renderReflectionTabBadge,
} from './reflectionBadge.js';

export { applyReflectionWorkspaceData, renderReflectionToolbarButton, renderReflectionTabBadge };

export function renderReflectionWorkspace() {
    const cf = state.cardfile;
    const refl = cf.reflection || {};
    const btnDesc = describeReflectionButton(refl.buttonState, refl.running, refl.progress);
    const btnState = refl.buttonState || { state: 'sleeping', totalQuotes: 0, newQuotesCount: 0, daysSinceRun: 0, thresholdDays: 7 };
    const latest = refl.latestRun;
    const summary = latest?.summary || null;
    const clusters = latest?.clusters || [];
    const llmCfg = refl.llmSettings || { enabled: true, baseUrl: 'http://127.0.0.1:1234/v1', model: '' };

    const quotesById = new Map((cf.quotes || []).map((q) => [Number(q.id), q]));

    const progressHtml = refl.running
        ? `
        <div class="cf-refl-progress">
            <div class="cf-refl-progress__head">
                <span>⏳ ${escHtml(refl.progress?.message || 'Выполняем осмысление картотеки…')}</span>
                <strong>${Number(refl.progress?.progress || 15)}%</strong>
            </div>
            <div class="cf-refl-progress__bar">
                <div class="cf-refl-progress__fill" style="width:${Math.max(8, Math.min(100, Number(refl.progress?.progress || 15)))}%"></div>
            </div>
        </div>
    `
        : '';

    const lastRunTimeStr = btnState.lastRunAtMs
        ? new Date(btnState.lastRunAtMs).toLocaleString('ru-RU', { dateStyle: 'medium', timeStyle: 'short' })
        : 'ещё не запускалось';

    let engineBadge = `<span class="cf-refl-engine-pill">⚙ Автономный Go-движок</span>`;
    if (summary?.llmStatus === 'used') {
        engineBadge = `<span class="cf-refl-engine-pill cf-refl-engine-pill--llm" title="${escAttr(summary.llmMessage || '')}">🤖 LM Studio · ${escHtml(summary.llmModel || 'auto')}</span>`;
    } else if (summary?.llmStatus === 'fallback') {
        engineBadge = `<span class="cf-refl-engine-pill cf-refl-engine-pill--fallback" title="${escAttr(summary.llmMessage || '')}">⚙ Go-движок (fallback)</span>`;
    } else if (!llmCfg.enabled) {
        engineBadge = `<span class="cf-refl-engine-pill">⚙ Только Go-движок (LLM откл.)</span>`;
    }

    const heroHtml = `
        <section class="cf-refl-hero">
            <div class="cf-refl-hero__top">
                <div class="cf-refl-hero__title-wrap">
                    <div class="cf-refl-hero__badges">
                        <span class="cf-refl-state-pill cf-refl-state-pill--${btnDesc.mode}">
                            ${btnDesc.mode === 'calling' ? '✨ Зовёт (≥ 7 дн. / новые записи)' : btnDesc.mode === 'running' ? '⏳ В процессе' : '🌙 Спит (< 7 дн.)'}
                        </span>
                        ${engineBadge}
                    </div>
                    <p class="cf-refl-hero__meta">
                        Последний анализ: <strong>${escHtml(lastRunTimeStr)}</strong> ·
                        Всего цитат: <strong>${Number(btnState.totalQuotes || 0)}</strong> ·
                        Новых с прошлого раза: <strong>${Number(btnState.newQuotesCount || 0)}</strong>
                    </p>
                </div>
                <div class="cf-refl-hero__actions">
                    <button type="button" class="cf-card-btn cf-card-btn--primary" id="cf-refl-run-now-btn" ${refl.running ? 'disabled' : ''}>
                        ${latest ? '✨ Переосмыслить сейчас' : '✨ Запустить осмысление'}
                    </button>
                    <button type="button" class="cf-card-btn" id="cf-refl-llm-settings-btn" title="Подключение к локальному OpenAI-совместимому серверу LM Studio">
                        ⚙ LM Studio
                    </button>
                    <button type="button" class="cf-card-btn" id="cf-new-note-btn">+ Новый вывод</button>
                </div>
            </div>
            ${progressHtml}
            ${
                summary
                    ? `
                <div class="cf-refl-overview">${escHtml(summary.overview || '')}</div>
                ${
                    !summary.hasEnoughData && summary.lowDataNotice
                        ? `<div class="cf-refl-lowdata-banner">⚠ ${escHtml(summary.lowDataNotice)}</div>`
                        : ''
                }
                <div class="cf-refl-kpis">
                    <div class="cf-refl-kpi"><strong>${clusters.length}</strong><span>Кластеров</span></div>
                    <div class="cf-refl-kpi"><strong>${(summary.singletons || []).length}</strong><span>Одиночных</span></div>
                    <div class="cf-refl-kpi"><strong>${(summary.metaTagProposals || []).length}</strong><span>Метатегов-кандидатов</span></div>
                    <div class="cf-refl-kpi"><strong>${(summary.crossCuttingAxes || []).length}</strong><span>Сквозных осей</span></div>
                    <div class="cf-refl-kpi"><strong>${(summary.matrixRows || []).length}</strong><span>Строк матрицы</span></div>
                </div>
            `
                    : `
                <div class="cf-refl-empty-intro">
                    <strong>Аналитический Слой 2 готов к запуску.</strong>
                    Движок локально (без блокировки чтения) сгруппирует похожие цитаты по русским словоформам, предложит метатеги-зонтики,
                    подсветит перекосы и пустые ячейки в смысловой матрице и выявит сквозные оси между темами.
                    При запущенном LM Studio (${escHtml(llmCfg.baseUrl || 'http://127.0.0.1:1234/v1')}) формулировки автоматически обогащаются,
                    а при его отсутствии применяется чистый автономный Go-движок.
                </div>
            `
            }
        </section>
    `;

    if (!latest || !summary) {
        return heroHtml;
    }

    const proposalsHtml = renderProposalsSection(summary.metaTagProposals || [], cf.metaTags || []);
    const matrixHtml = renderMatrixSection(summary.matrixRows || []);
    const axesHtml = renderAxesSection(summary.crossCuttingAxes || [], quotesById);
    const clustersHtml = renderClustersSection(clusters, summary.singletons || [], quotesById, refl);
    const notesHtml = renderReflectionRepoNotesSection(cf.notes || []);

    return `
        ${heroHtml}
        ${proposalsHtml}
        ${matrixHtml}
        ${axesHtml}
        ${clustersHtml}
        ${notesHtml}
    `;
}

function renderProposalsSection(proposals, existingMetaTags) {
    if (!proposals || proposals.length === 0) {
        return `
            <section class="cf-section-block cf-refl-section">
                <h3 class="cf-section-title">🌐 Предложения метатегов-зонтиков</h3>
                <div class="cf-refl-empty-box">Пока не найдено пар тегов с устойчивой совстречаемостью. Вы можете создать метатег вручную во вкладке «По тегам».</div>
            </section>
        `;
    }

    return `
        <section class="cf-section-block cf-refl-section">
            <div class="cf-refl-section-head">
                <h3 class="cf-section-title">🌐 Растущие метатеги-зонтики (${proposals.length})</h3>
                <span class="cf-muted-hint">Исходные частные теги на цитатах не удаляются и не перезаписываются</span>
            </div>
            <div class="cf-cards-grid">
                ${proposals
                    .map((p, idx) => {
                        const existingMatch = existingMetaTags.find((m) => Number(m.id) === Number(p.existingMetaTagId));
                        const isExpand = p.actionType === 'expand';
                        const isGrouped = p.actionType === 'grouped' || (existingMatch && (p.memberTagIds || []).every((id) => (existingMatch.memberTagIds || []).includes(id)));
                        const statusText = isGrouped
                            ? `✓ Уже в «${existingMatch?.name || p.existingMetaTagName}»`
                            : isExpand
                              ? `🌱 Расширить «${p.existingMetaTagName}»`
                              : '✨ Новый зонтик';
                        return `
                        <article class="cf-quote-card cf-quote-card--anchor">
                            <div class="cf-quote-card__head">
                                <span class="cf-role-badge">${escHtml(statusText)}</span>
                                <span class="cf-status-pill cf-status-pill--processed">Совместно: ${Number(p.coOccurrenceCount || 0)}</span>
                            </div>
                            <label class="cf-refl-inline-field">
                                <span class="cf-filter-label">Название зонтика (можно переименовать):</span>
                                <input type="text" class="book-modal__input cf-refl-input" id="cf-proposal-name-${idx}" value="${escAttr(p.suggestedName)}" />
                            </label>
                            <div class="cf-tags-row">
                                ${(p.memberTagNames || []).map((name) => `<span class="cf-tag-chip">#${escHtml(name)}</span>`).join('')}
                            </div>
                            <div class="cf-quote-card__comment">${escHtml(p.rationale || '')}</div>
                            <div class="cf-quote-card__actions">
                                ${
                                    isGrouped
                                        ? `<button type="button" class="cf-card-btn cf-card-btn--primary" data-cf-open-metatag="${Number(existingMatch?.id || p.existingMetaTagId)}">🃏 Открыть в пасьянсе</button>`
                                        : `<button type="button" class="cf-card-btn cf-card-btn--primary" data-cf-accept-proposal="${idx}">
                                            ${isExpand ? '🌱 Расширить зонтик' : '✓ Принять зонтик'}
                                           </button>`
                                }
                            </div>
                        </article>`;
                    })
                    .join('')}
            </div>
        </section>
    `;
}

function renderMatrixSection(rows) {
    if (!rows || rows.length === 0) return '';
    return `
        <section class="cf-section-block cf-refl-section">
            <div class="cf-refl-section-head">
                <h3 class="cf-section-title">⚖ Смысловая матрица (тег / метатег × роль)</h3>
                <span class="cf-muted-hint">Нажмите на строку, чтобы открыть пасьянс по тегу · пустые красные ячейки и перекосы подсвечены</span>
            </div>
            <div class="cf-matrix-wrap">
                <table class="cf-matrix-table">
                    <thead>
                        <tr>
                            <th>Тег / Метатег</th>
                            <th>Всего</th>
                            <th>🟡 Цитата</th>
                            <th>🟢 Факт/За</th>
                            <th>🔴 Спорно</th>
                            <th>Наблюдение</th>
                        </tr>
                    </thead>
                    <tbody>
                        ${rows
                            .map((row) => {
                                const vis = formatMatrixRowVisuals(row);
                                const openAttr =
                                    row.kind === 'metatag'
                                        ? `data-cf-matrix-metatag="${Number(row.metaTagId)}"`
                                        : `data-cf-matrix-tag="${escAttr(row.normalized)}"`;
                                return `
                                <tr class="cf-matrix-row ${vis.lowData ? 'cf-matrix-row--low' : row.hasSkew ? 'cf-matrix-row--skew' : ''}" ${openAttr} title="Открыть пасьянс для ${escAttr(row.label)}">
                                    <td class="cf-matrix-label">
                                        <span>${escHtml(row.label)}</span>
                                        ${row.memberTags?.length ? `<small class="cf-matrix-sub">${escHtml(row.memberTags.join(', '))}</small>` : ''}
                                    </td>
                                    <td class="cf-matrix-num"><strong>${row.total}</strong></td>
                                    <td class="${vis.cellClass('yellow')}">${row.yellowCount}</td>
                                    <td class="${vis.cellClass('green')}">${row.greenCount}</td>
                                    <td class="${vis.cellClass('red')}">${row.redCount}${vis.hasEmptyRed ? ' <span class="cf-matrix-alert-dot" title="Пустая красная ячейка">⚠</span>' : ''}</td>
                                    <td><span class="cf-matrix-badge ${vis.statusBadgeCls}">${escHtml(vis.statusBadgeText)}</span></td>
                                </tr>`;
                            })
                            .join('')}
                    </tbody>
                </table>
            </div>
        </section>
    `;
}

function renderAxesSection(axes, quotesById) {
    if (!axes || axes.length === 0) {
        return `
            <section class="cf-section-block cf-refl-section">
                <h3 class="cf-section-title">🧭 Сквозные оси между корзинами</h3>
                <div class="cf-refl-empty-box">Сквозные мотивы между разными темами пока не проявились.</div>
            </section>
        `;
    }

    return `
        <section class="cf-section-block cf-refl-section">
            <div class="cf-refl-section-head">
                <h3 class="cf-section-title">🧭 Сквозные оси между корзинами (${axes.length})</h3>
                <span class="cf-muted-hint">Повторяющиеся идеи, связывающие независимые теговые корзины</span>
            </div>
            <div class="cf-cards-grid">
                ${axes
                    .map((ax, idx) => {
                        const members = (ax.quoteIds || []).map((id) => quotesById.get(Number(id))).filter(Boolean);
                        return `
                        <article class="cf-quote-card cf-quote-card--note">
                            <div class="cf-quote-card__head">
                                <span class="cf-role-badge">🧭 Сквозная ось</span>
                                <span class="cf-status-pill cf-status-pill--repository">Корзин: ${(ax.bucketLabels || []).length} · Цитат: ${(ax.quoteIds || []).length}</span>
                            </div>
                            <h4 class="cf-note-title">${escHtml(ax.title)}</h4>
                            <div class="cf-tags-row">
                                ${(ax.bucketLabels || []).map((b) => `<span class="cf-tag-chip">${escHtml(b)}</span>`).join('')}
                            </div>
                            ${ax.representative ? `<blockquote class="cf-quote-card__text">«${escHtml(ax.representative)}»</blockquote>` : ''}
                            <div class="cf-quote-card__comment">${escHtml(ax.description || '')}</div>
                            ${
                                members.length > 0
                                    ? `<div class="cf-refl-mini-quotes">
                                        ${members
                                            .slice(0, 4)
                                            .map(
                                                (q) => `
                                            <button type="button" class="cf-refl-mini-q" data-cf-refl-jump-quote="${q.id}" title="Открыть в книге">
                                                ${q.role === 'green' ? '🟢' : q.role === 'red' ? '🔴' : '🟡'} ${escHtml(q.text.slice(0, 88))}${q.text.length > 88 ? '…' : ''} ↗
                                            </button>`
                                            )
                                            .join('')}
                                       </div>`
                                    : ''
                            }
                            <div class="cf-quote-card__actions">
                                <button type="button" class="cf-card-btn cf-card-btn--primary" data-cf-axis-note="${idx}">📌 Вывод в копилку</button>
                            </div>
                        </article>`;
                    })
                    .join('')}
            </div>
        </section>
    `;
}

function renderClustersSection(clusters, singletons, quotesById, refl) {
    const mergeMode = Boolean(refl.mergeMode);
    const mergeSet = refl.mergeSelectedIds || new Set();
    const expandedSet = refl.expandedClusterIds || new Set();
    const editingId = Number(refl.editingClusterId || 0);

    const mergeToolbar = `
        <div class="cf-refl-cluster-controls">
            ${
                clusters.length >= 2
                    ? mergeMode
                        ? `
                        <input type="text" id="cf-refl-merge-title" class="book-modal__input cf-refl-merge-input" placeholder="Название объединённого кластера…" />
                        <button type="button" class="cf-card-btn cf-card-btn--primary" id="cf-refl-merge-confirm" ${mergeSet.size < 2 ? 'disabled' : ''}>
                            ✓ Объединить (${mergeSet.size})
                        </button>
                        <button type="button" class="cf-card-btn" id="cf-refl-merge-cancel">Отмена</button>
                    `
                        : `<button type="button" class="cf-card-btn" id="cf-refl-merge-toggle">🔗 Объединить кластеры</button>`
                    : ''
            }
        </div>
    `;

    const clustersGrid =
        clusters.length > 0
            ? `
        <div class="cf-cards-grid">
            ${clusters
                .map((c) => {
                    const isEditing = editingId === Number(c.id);
                    const isExpanded = expandedSet.has(Number(c.id));
                    const isMergePicked = mergeSet.has(Number(c.id));
                    const memberQuotes = (c.quoteIds || []).map((id) => quotesById.get(Number(id))).filter(Boolean);
                    const pct = Math.round(Number(c.confidenceScore || 0) * 100);
                    return `
                    <article class="cf-quote-card ${c.isCrossCutting ? 'cf-quote-card--note' : 'cf-quote-card--yellow'} ${isMergePicked ? 'cf-refl-card--picked' : ''}">
                        <div class="cf-quote-card__head">
                            <span class="cf-role-badge">
                                ${mergeMode ? `<input type="checkbox" data-cf-merge-pick="${c.id}" ${isMergePicked ? 'checked' : ''} /> ` : ''}
                                ${c.isCrossCutting ? '🧭 Сквозной кластер' : '🧩 Кластер'}
                            </span>
                            <span class="cf-status-pill cf-status-pill--processed">Цитат: ${(c.quoteIds || []).length} · сходство ${pct}%</span>
                        </div>
                        ${
                            isEditing
                                ? `
                            <div class="cf-refl-rename-row">
                                <input type="text" id="cf-cluster-title-input-${c.id}" class="book-modal__input cf-refl-input" value="${escAttr(c.title)}" />
                                <button type="button" class="cf-card-btn cf-card-btn--ok" data-cf-save-cluster-title="${c.id}">✓</button>
                                <button type="button" class="cf-card-btn" data-cf-cancel-cluster-title="1">✕</button>
                            </div>`
                                : `<h4 class="cf-note-title">${escHtml(c.title)}</h4>`
                        }
                        ${
                            c.keywords?.length
                                ? `<div class="cf-tags-row">
                                    ${c.keywords.map((kw) => `<span class="cf-status-pill">${escHtml(kw)}</span>`).join('')}
                                    ${(c.tagNames || []).map((t) => `<button type="button" class="cf-tag-chip" data-cf-jump-tag="${escAttr(t.toLowerCase())}">#${escHtml(t)}</button>`).join('')}
                                   </div>`
                                : ''
                        }
                        ${c.representative ? `<blockquote class="cf-quote-card__text">«${escHtml(c.representative)}»</blockquote>` : ''}
                        ${c.insight ? `<div class="cf-quote-card__comment">${escHtml(c.insight)}</div>` : ''}
                        <div class="cf-context-wrap">
                            <button type="button" class="cf-context-toggle" data-cf-toggle-cluster-quotes="${c.id}">
                                ${isExpanded ? `▾ Скрыть состав кластера (${memberQuotes.length})` : `▸ Состав и правка кластера (${memberQuotes.length})`}
                            </button>
                            ${
                                isExpanded
                                    ? `
                                <div class="cf-refl-cluster-members">
                                    ${memberQuotes
                                        .map(
                                            (q) => `
                                        <div class="cf-refl-member-item">
                                            <div class="cf-refl-member-item__text">
                                                <span>${q.role === 'green' ? '🟢' : q.role === 'red' ? '🔴' : '🟡'}</span>
                                                <span>«${escHtml(q.text)}»</span>
                                            </div>
                                            <div class="cf-refl-member-item__acts">
                                                <button type="button" class="cf-card-btn cf-card-btn--small" data-cf-refl-jump-quote="${q.id}">↗ В книгу</button>
                                                ${
                                                    memberQuotes.length >= 2
                                                        ? `<button type="button" class="cf-card-btn cf-card-btn--small" data-cf-split-cluster-quote="${c.id}:${q.id}" title="Вынести в отдельный кластер">✂ Отделить</button>`
                                                        : ''
                                                }
                                                <button type="button" class="cf-card-btn cf-card-btn--small cf-card-btn--danger-ghost" data-cf-remove-cluster-quote="${c.id}:${q.id}" title="Убрать цитату из кластера">×</button>
                                            </div>
                                        </div>`
                                        )
                                        .join('')}
                                </div>`
                                    : ''
                            }
                        </div>
                        <div class="cf-quote-card__actions">
                            <button type="button" class="cf-card-btn cf-card-btn--primary" data-cf-cluster-note="${c.id}">📌 Вывод в копилку</button>
                            <button type="button" class="cf-card-btn" data-cf-rename-cluster="${c.id}">✎ Переименовать</button>
                        </div>
                    </article>`;
                })
                .join('')}
        </div>
    `
            : `<div class="cf-refl-empty-box">Устойчивых многоцитатных кластеров пока не обнаружено.</div>`;

    const singletonsOpen = Boolean(refl.singletonsOpen);
    const singletonsHtml =
        singletons && singletons.length > 0
            ? `
        <div class="cf-refl-singletons">
            <button type="button" class="cf-context-toggle" id="cf-refl-singletons-toggle">
                ${singletonsOpen ? `▾ Скрыть одиночных кандидатов (${singletons.length})` : `▸ Одиночные кандидаты без пары (${singletons.length})`}
            </button>
            ${
                singletonsOpen
                    ? `<div class="cf-cards-grid">
                        ${singletons
                            .map(
                                (s) => `
                            <article class="cf-quote-card cf-quote-card--compact cf-quote-card--${escAttr(s.role || 'yellow')}">
                                <div class="cf-quote-card__head">
                                    <span class="cf-role-badge">Одиночный кандидат</span>
                                    ${s.lowDataNotice ? `<span class="cf-status-pill cf-status-pill--inbox" title="${escAttr(s.lowDataNotice)}">⚠ Мало данных</span>` : ''}
                                </div>
                                <blockquote class="cf-quote-card__text">«${escHtml(s.text)}»</blockquote>
                                <div class="cf-tags-row">
                                    ${(s.tags || []).map((t) => `<span class="cf-tag-chip">#${escHtml(t)}</span>`).join('')}
                                    ${(s.keywords || []).map((k) => `<span class="cf-status-pill">${escHtml(k)}</span>`).join('')}
                                </div>
                                ${s.lowDataNotice ? `<div class="cf-refl-lowdata-inline">${escHtml(s.lowDataNotice)}</div>` : ''}
                                <div class="cf-quote-card__actions">
                                    <button type="button" class="cf-card-btn cf-card-btn--primary" data-cf-refl-jump-quote="${s.quoteId}">↗ В книгу</button>
                                </div>
                            </article>`
                            )
                            .join('')}
                       </div>`
                    : ''
            }
        </div>
    `
            : '';

    return `
        <section class="cf-section-block cf-refl-section">
            <div class="cf-refl-section-head">
                <h3 class="cf-section-title">🧩 Смысловые кластеры (${clusters.length})</h3>
                ${mergeToolbar}
            </div>
            ${clustersGrid}
            ${singletonsHtml}
        </section>
    `;
}

function renderReflectionRepoNotesSection(notes) {
    const repoNotes = (notes || []).filter((n) => n.status === 'repository');
    const archNotes = (notes || []).filter((n) => n.status === 'archive');
    return `
        <section class="cf-section-block cf-refl-section">
            <div class="cf-refl-section-head">
                <h3 class="cf-section-title">📜 Копилка выводов (${repoNotes.length} активных · ${archNotes.length} в архиве)</h3>
                <div class="cf-refl-cluster-controls">
                    <button type="button" class="cf-card-btn cf-card-btn--primary" id="cf-new-note-btn">+ Новый вывод</button>
                    <button type="button" class="cf-card-btn" data-cf-tab="archive">Открыть «Выводы и архив» →</button>
                </div>
            </div>
            ${
                repoNotes.length > 0
                    ? `<div class="cf-cards-grid">
                        ${repoNotes
                            .slice(0, 6)
                            .map(
                                (n) => `
                            <article class="cf-quote-card cf-quote-card--note">
                                <div class="cf-quote-card__head">
                                    <span class="cf-role-badge">📌 Вывод (repository)</span>
                                </div>
                                <h4 class="cf-note-title">${escHtml(n.title)}</h4>
                                ${n.body ? `<div class="cf-note-body">${escHtml(n.body)}</div>` : ''}
                                <div class="cf-quote-card__actions">
                                    <button type="button" class="cf-card-btn" data-cf-edit-note="${n.id}">✎ Править</button>
                                    <button type="button" class="cf-card-btn" data-cf-toggle-note-status="${n.id}" data-next-status="archive">📦 В архив</button>
                                </div>
                            </article>`
                            )
                            .join('')}
                       </div>`
                    : `<div class="cf-refl-empty-box">Сохраняйте выводы прямо из кластеров или сквозных осей кнопкой «📌 Вывод в копилку», а затем переносите завершённые мысли в архив.</div>`
            }
        </section>
    `;
}

export async function triggerReflectionRun({ onRenderBookcase, onRenderSidebar, showToast }) {
    const refl = state.cardfile.reflection;
    if (refl.running) return;
    refl.running = true;
    refl.progress = { visible: true, phase: 'collecting', progress: 12, message: 'Запуск осмысления…' };
    state.cardfile.tab = 'reflection';
    onRenderBookcase?.();

    try {
        const data = await api.runReflection('manual');
        applyReflectionWorkspaceData(data);
        refl.running = false;
        refl.progress = null;
        onRenderSidebar?.();
        if (state.activeSourceType === 'cardfile') {
            onRenderBookcase?.();
        }
        const usedModel = data?.latestRun?.summary?.llmModel;
        const status = data?.latestRun?.summary?.llmStatus;
        if (status === 'used' && usedModel) {
            showToast?.(`Осмысление завершено (LM Studio: ${usedModel})`);
        } else {
            showToast?.('Осмысление завершено автономным Go-движком');
        }
    } catch (err) {
        refl.running = false;
        refl.progress = null;
        if (state.activeSourceType === 'cardfile') {
            onRenderBookcase?.();
        }
        showToast?.(`Ошибка осмысления: ${err}`, true);
    }
}

export function wireReflectionEvents(bookcaseEl, { openNoteModal, jumpToEntry, refreshAll, onRenderBookcase, onRenderSidebar, showToast }) {
    window.addEventListener('myrreader:reflection-progress', (ev) => {
        const p = ev.detail;
        const refl = state.cardfile.reflection;
        if (!refl) return;
        refl.progress = p;
        if (p && p.visible) refl.running = true;
        else if (p && (p.phase === 'done' || p.phase === 'error')) refl.running = false;
        if (state.activeSourceType === 'cardfile' && state.cardfile.tab === 'reflection') {
            onRenderBookcase?.();
        }
    });

    bookcaseEl.addEventListener('change', (e) => {
        if (state.activeSourceType !== 'cardfile') return;
        const pick = e.target.closest('[data-cf-merge-pick]');
        if (pick) {
            const cid = Number(pick.dataset.cfMergePick);
            const set = state.cardfile.reflection.mergeSelectedIds || new Set();
            if (pick.checked) set.add(cid);
            else set.delete(cid);
            state.cardfile.reflection.mergeSelectedIds = set;
            onRenderBookcase?.();
        }
    });

    bookcaseEl.addEventListener('click', async (e) => {
        if (state.activeSourceType !== 'cardfile') return;
        const refl = state.cardfile.reflection;

        if (e.target.closest('#cf-reflect-btn') || e.target.closest('#cf-refl-run-now-btn')) {
            await triggerReflectionRun({ onRenderBookcase, onRenderSidebar, showToast });
            return;
        }

        if (e.target.closest('#cf-refl-llm-settings-btn')) {
            openLLMSettingsModal({
                onSaved: () => onRenderBookcase?.(),
                showToast,
            });
            return;
        }

        const acceptBtn = e.target.closest('[data-cf-accept-proposal]');
        if (acceptBtn) {
            const idx = Number(acceptBtn.dataset.cfAcceptProposal);
            const prop = refl.latestRun?.summary?.metaTagProposals?.[idx];
            if (!prop) return;
            const nameInput = document.getElementById(`cf-proposal-name-${idx}`);
            const chosenName = (nameInput?.value || prop.suggestedName || '').trim();
            if (!chosenName) {
                showToast?.('Укажите название метатега-зонтика', true);
                return;
            }
            try {
                const src = refl.latestRun?.summary?.llmStatus === 'used' ? 'llm' : 'auto';
                const saved = await api.acceptMetaTagProposal(
                    chosenName,
                    prop.memberTagIds || [],
                    Number(prop.existingMetaTagId || 0),
                    src
                );
                if (saved?.id) {
                    prop.existingMetaTagId = saved.id;
                    prop.existingMetaTagName = saved.name;
                    prop.suggestedName = saved.name;
                    prop.actionType = 'grouped';
                }
                await refreshAll(`Метатег-зонтик «${chosenName}» сохранён (исходные теги сохранены)`);
            } catch (err) {
                showToast?.(`Ошибка сохранения метатега: ${err}`, true);
            }
            return;
        }

        const openMetaBtn = e.target.closest('[data-cf-open-metatag]');
        if (openMetaBtn) {
            state.cardfile.selectedMetaTagId = Number(openMetaBtn.dataset.cfOpenMetatag || 0);
            state.cardfile.tab = 'tags';
            onRenderBookcase?.();
            return;
        }

        const matrixTagRow = e.target.closest('[data-cf-matrix-tag]');
        if (matrixTagRow) {
            state.cardfile.selectedMetaTagId = 0;
            state.cardfile.selectedTag = matrixTagRow.dataset.cfMatrixTag || '__all__';
            state.cardfile.tab = 'tags';
            onRenderBookcase?.();
            return;
        }

        const matrixMetaRow = e.target.closest('[data-cf-matrix-metatag]');
        if (matrixMetaRow) {
            state.cardfile.selectedMetaTagId = Number(matrixMetaRow.dataset.cfMatrixMetatag || 0);
            state.cardfile.tab = 'tags';
            onRenderBookcase?.();
            return;
        }

        const jumpQuoteBtn = e.target.closest('[data-cf-refl-jump-quote]');
        if (jumpQuoteBtn) {
            const qid = Number(jumpQuoteBtn.dataset.cfReflJumpQuote);
            const q = (state.cardfile.quotes || []).find((x) => Number(x.id) === qid);
            if (q) jumpToEntry?.(q);
            return;
        }

        const axisNoteBtn = e.target.closest('[data-cf-axis-note]');
        if (axisNoteBtn) {
            const idx = Number(axisNoteBtn.dataset.cfAxisNote);
            const ax = refl.latestRun?.summary?.crossCuttingAxes?.[idx];
            if (!ax) return;
            const qMap = new Map((state.cardfile.quotes || []).map((q) => [Number(q.id), q]));
            const draft = buildAxisNoteDraft(ax, qMap);
            openNoteModal?.(draft, { onSaved: refreshAll, showToast });
            return;
        }

        const clusterNoteBtn = e.target.closest('[data-cf-cluster-note]');
        if (clusterNoteBtn) {
            const cid = Number(clusterNoteBtn.dataset.cfClusterNote);
            const cl = (refl.latestRun?.clusters || []).find((c) => Number(c.id) === cid);
            if (!cl) return;
            const qMap = new Map((state.cardfile.quotes || []).map((q) => [Number(q.id), q]));
            const draft = buildClusterNoteDraft(cl, qMap);
            openNoteModal?.(draft, { onSaved: refreshAll, showToast });
            return;
        }

        const renameBtn = e.target.closest('[data-cf-rename-cluster]');
        if (renameBtn) {
            refl.editingClusterId = Number(renameBtn.dataset.cfRenameCluster);
            onRenderBookcase?.();
            document.getElementById(`cf-cluster-title-input-${refl.editingClusterId}`)?.focus();
            return;
        }

        if (e.target.closest('[data-cf-cancel-cluster-title]')) {
            refl.editingClusterId = 0;
            onRenderBookcase?.();
            return;
        }

        const saveTitleBtn = e.target.closest('[data-cf-save-cluster-title]');
        if (saveTitleBtn) {
            const cid = Number(saveTitleBtn.dataset.cfSaveClusterTitle);
            const inp = document.getElementById(`cf-cluster-title-input-${cid}`);
            const newTitle = (inp?.value || '').trim();
            const cl = (refl.latestRun?.clusters || []).find((c) => Number(c.id) === cid);
            if (!newTitle || !cl) return;
            try {
                const updated = await api.updateReflectionCluster(cid, newTitle, cl.quoteIds || []);
                applyReflectionWorkspaceData(updated);
                refl.editingClusterId = 0;
                onRenderBookcase?.();
                showToast?.('Название кластера обновлено');
            } catch (err) {
                showToast?.(`Ошибка переименования кластера: ${err}`, true);
            }
            return;
        }

        const toggleClusterQuotes = e.target.closest('[data-cf-toggle-cluster-quotes]');
        if (toggleClusterQuotes) {
            const cid = Number(toggleClusterQuotes.dataset.cfToggleClusterQuotes);
            const set = refl.expandedClusterIds || new Set();
            if (set.has(cid)) set.delete(cid);
            else set.add(cid);
            refl.expandedClusterIds = set;
            onRenderBookcase?.();
            return;
        }

        const removeQuoteBtn = e.target.closest('[data-cf-remove-cluster-quote]');
        if (removeQuoteBtn) {
            const [cidStr, qidStr] = String(removeQuoteBtn.dataset.cfRemoveClusterQuote || '').split(':');
            const cid = Number(cidStr);
            const qid = Number(qidStr);
            const cl = (refl.latestRun?.clusters || []).find((c) => Number(c.id) === cid);
            if (!cl) return;
            const remaining = (cl.quoteIds || []).filter((id) => Number(id) !== qid);
            try {
                const updated = await api.updateReflectionCluster(cid, cl.title, remaining);
                applyReflectionWorkspaceData(updated);
                onRenderBookcase?.();
                showToast?.(remaining.length === 0 ? 'Кластер удалён (цитат не осталось)' : 'Цитата убрана из кластера');
            } catch (err) {
                showToast?.(`Ошибка обновления кластера: ${err}`, true);
            }
            return;
        }

        const splitQuoteBtn = e.target.closest('[data-cf-split-cluster-quote]');
        if (splitQuoteBtn) {
            const [cidStr, qidStr] = String(splitQuoteBtn.dataset.cfSplitClusterQuote || '').split(':');
            const cid = Number(cidStr);
            const qid = Number(qidStr);
            const q = (state.cardfile.quotes || []).find((x) => Number(x.id) === qid);
            const draftTitle = q ? q.text.split(/\s+/).slice(0, 4).join(' ') : 'Отделённый кластер';
            try {
                const updated = await api.splitReflectionCluster(cid, draftTitle, [qid]);
                applyReflectionWorkspaceData(updated);
                onRenderBookcase?.();
                showToast?.('Цитата вынесена в отдельный кластер');
            } catch (err) {
                showToast?.(`Ошибка разделения кластера: ${err}`, true);
            }
            return;
        }

        if (e.target.closest('#cf-refl-merge-toggle')) {
            refl.mergeMode = true;
            refl.mergeSelectedIds = new Set();
            onRenderBookcase?.();
            return;
        }

        if (e.target.closest('#cf-refl-merge-cancel')) {
            refl.mergeMode = false;
            refl.mergeSelectedIds = new Set();
            onRenderBookcase?.();
            return;
        }

        if (e.target.closest('#cf-refl-merge-confirm')) {
            const ids = Array.from(refl.mergeSelectedIds || []);
            if (ids.length < 2 || !refl.latestRun?.run?.id) return;
            const title = (document.getElementById('cf-refl-merge-title')?.value || '').trim();
            try {
                const updated = await api.mergeReflectionClusters(refl.latestRun.run.id, ids, title);
                applyReflectionWorkspaceData(updated);
                refl.mergeMode = false;
                refl.mergeSelectedIds = new Set();
                onRenderBookcase?.();
                showToast?.('Кластеры объединены');
            } catch (err) {
                showToast?.(`Ошибка объединения кластеров: ${err}`, true);
            }
            return;
        }

        if (e.target.closest('#cf-refl-singletons-toggle')) {
            refl.singletonsOpen = !refl.singletonsOpen;
            onRenderBookcase?.();
        }
    });
}

function openLLMSettingsModal({ onSaved, showToast }) {
    const existing = document.getElementById('cf-modal-backdrop');
    if (existing) existing.remove();

    const backdrop = document.createElement('div');
    backdrop.id = 'cf-modal-backdrop';
    backdrop.className = 'book-modal-backdrop';
    const close = () => backdrop.remove();
    backdrop.addEventListener('click', (e) => {
        if (e.target === backdrop) close();
    });
    document.body.appendChild(backdrop);

    const cfg = { ...(state.cardfile.reflection.llmSettings || { enabled: true, baseUrl: 'http://127.0.0.1:1234/v1', model: '', timeoutSeconds: 25 }) };
    let probedModels = [];
    let probeStatusText = 'Нажмите «Проверить сервер», чтобы подтянуть модели из /v1/models.';
    let probeOk = null;

    const render = () => {
        const modelChoices = Array.from(new Set([...(probedModels || []), ...(cfg.model ? [cfg.model] : [])]));
        backdrop.innerHTML = `
            <div class="book-modal cf-modal" role="dialog" aria-modal="true" aria-labelledby="cf-llm-title">
                <div class="book-modal__header">
                    <h3 id="cf-llm-title">Настройка локальной модели (LM Studio / OpenAI /v1)</h3>
                    <button type="button" id="cf-modal-close" class="icon-btn" title="Закрыть">✕</button>
                </div>
                <form id="cf-llm-form" class="book-modal__form">
                    <label class="cf-mt-member-check">
                        <input type="checkbox" id="cf-llm-enabled" ${cfg.enabled ? 'checked' : ''} />
                        <span>Использовать локальный сервер для смыслового обогащения (с авто-fallback на Go-движок)</span>
                    </label>
                    <label class="book-modal__field">
                        <span>URL OpenAI-совместимого API</span>
                        <div class="cf-tag-input-row">
                            <input type="text" id="cf-llm-url" class="book-modal__input" value="${escAttr(cfg.baseUrl || 'http://127.0.0.1:1234/v1')}" placeholder="http://127.0.0.1:1234/v1" />
                            <button type="button" id="cf-llm-probe-btn" class="btn btn--small">🔍 Проверить сервер</button>
                        </div>
                    </label>
                    <div class="cf-refl-probe-status ${probeOk === true ? 'cf-refl-probe-status--ok' : probeOk === false ? 'cf-refl-probe-status--warn' : ''}">
                        ${escHtml(probeStatusText)}
                    </div>
                    <label class="book-modal__field">
                        <span>Выбор модели (модель-агностично)</span>
                        <select id="cf-llm-model" class="book-modal__input">
                            <option value="" ${!cfg.model ? 'selected' : ''}>Автовыбор (первая доступная чат-модель)</option>
                            ${modelChoices.map((m) => `<option value="${escAttr(m)}" ${cfg.model === m ? 'selected' : ''}>${escHtml(m)}</option>`).join('')}
                        </select>
                    </label>
                    <label class="book-modal__field">
                        <span>Таймаут ответа модели (сек)</span>
                        <input type="number" id="cf-llm-timeout" class="book-modal__input" min="5" max="120" value="${Number(cfg.timeoutSeconds || 25)}" />
                    </label>
                    <div class="book-modal__footer book-modal__footer--form">
                        <button type="button" id="cf-modal-cancel" class="btn btn--small">Отмена</button>
                        <button type="submit" id="cf-modal-save" class="btn btn--primary btn--small">Сохранить</button>
                    </div>
                </form>
            </div>
        `;

        backdrop.querySelector('#cf-modal-close')?.addEventListener('click', close);
        backdrop.querySelector('#cf-modal-cancel')?.addEventListener('click', close);

        backdrop.querySelector('#cf-llm-probe-btn')?.addEventListener('click', async () => {
            cfg.enabled = Boolean(backdrop.querySelector('#cf-llm-enabled')?.checked);
            cfg.baseUrl = backdrop.querySelector('#cf-llm-url')?.value.trim() || cfg.baseUrl;
            probeStatusText = 'Опрашиваем /v1/models…';
            probeOk = null;
            render();
            try {
                const res = await api.probeLMStudio(cfg.baseUrl);
                if (res?.available) {
                    probedModels = res.models || [];
                    probeOk = true;
                    probeStatusText = `Подключено (${res.baseUrl}). Найдено моделей: ${probedModels.length}. Автовыбор: ${res.selectedModel || '—'}`;
                } else {
                    probedModels = [];
                    probeOk = false;
                    probeStatusText = `Сервер недоступен (${res?.error || 'нет ответа'}) — будет работать автономный Go-движок.`;
                }
            } catch (err) {
                probeOk = false;
                probeStatusText = `Ошибка опроса: ${err}`;
            }
            render();
        });

        backdrop.querySelector('#cf-llm-form')?.addEventListener('submit', async (e) => {
            e.preventDefault();
            const nextCfg = {
                enabled: Boolean(backdrop.querySelector('#cf-llm-enabled')?.checked),
                baseUrl: backdrop.querySelector('#cf-llm-url')?.value.trim() || 'http://127.0.0.1:1234/v1',
                model: backdrop.querySelector('#cf-llm-model')?.value || '',
                timeoutSeconds: Number(backdrop.querySelector('#cf-llm-timeout')?.value || 25),
            };
            try {
                const saved = await api.saveReflectionLLMSettings(nextCfg);
                state.cardfile.reflection.llmSettings = saved;
                close();
                onSaved?.();
                showToast?.('Настройки LM Studio сохранены');
            } catch (err) {
                showToast?.(`Ошибка сохранения настроек: ${err}`, true);
            }
        });
    };

    render();
}
