// Archivist-themed SVG+CSS sync progress indicator (used in Stage 4 sync pipeline).

function escapeHtml(str) {
    return String(str ?? '')
        .replace(/&/g, '&amp;')
        .replace(/</g, '&lt;')
        .replace(/>/g, '&gt;')
        .replace(/"/g, '&quot;');
}

function renderPhaseSVG(phase) {
    if (phase === 'positions') {
        return `
            <svg viewBox="0 0 148 44" class="archivist-scene" aria-hidden="true">
                <line x1="18" y1="22" x2="48" y2="22" stroke="#C89B3C" stroke-width="1.2" stroke-dasharray="3 3" opacity="0.65" />
                <line x1="100" y1="22" x2="130" y2="22" stroke="#C89B3C" stroke-width="1.2" stroke-dasharray="3 3" opacity="0.65" />
                <g transform="translate(74, 22)">
                    <rect x="-22" y="-13" width="44" height="27" rx="2.5" fill="#6E472B" stroke="#C89B3C" stroke-width="1" />
                    <rect x="-19" y="-11" width="18" height="23" rx="1.5" fill="#FBF5E6" />
                    <rect x="1" y="-11" width="18" height="23" rx="1.5" fill="#FBF5E6" />
                    <rect x="1" y="-11" width="18" height="23" rx="1.5" fill="#FFFDF7" stroke="#D9C7A3" stroke-width="0.8" class="archivist-anim-page" />
                    <path d="M6 -12 L10.5 -12 L10.5 17 L8.25 13.5 L6 17 Z" fill="#C93B2B" class="archivist-anim-ribbon" />
                </g>
            </svg>
        `;
    }

    if (phase === 'done') {
        return `
            <svg viewBox="0 0 148 44" class="archivist-scene" aria-hidden="true">
                <line x1="18" y1="22" x2="54" y2="22" stroke="#1FA463" stroke-width="1.3" opacity="0.6" />
                <line x1="94" y1="22" x2="130" y2="22" stroke="#1FA463" stroke-width="1.3" opacity="0.6" />
                <g transform="translate(74, 22)" class="archivist-anim-seal">
                    <circle cx="0" cy="0" r="14" fill="#B63526" stroke="#7A1D12" stroke-width="1" />
                    <circle cx="0" cy="0" r="10.5" fill="none" stroke="#E6C36A" stroke-width="1" opacity="0.85" />
                    <path d="M-4.5 0.5 L-1.2 3.8 L5 -3.5" fill="none" stroke="#FBF5E6" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" />
                </g>
            </svg>
        `;
    }

    if (phase === 'error') {
        return `
            <svg viewBox="0 0 148 44" class="archivist-scene" aria-hidden="true">
                <g transform="translate(74, 22)">
                    <circle cx="0" cy="0" r="13" fill="#FCE9E9" stroke="#C93B2B" stroke-width="1.4" />
                    <path d="M0 -6 L0 1 M0 5 L0 5.5" stroke="#C93B2B" stroke-width="2.2" stroke-linecap="round" />
                </g>
            </svg>
        `;
    }

    // Default: 'library' phase (books flying between shelf & cloud + brass loupe)
    return `
        <svg viewBox="0 0 148 44" class="archivist-scene" aria-hidden="true">
            <!-- Mini shelf -->
            <rect x="6" y="31" width="32" height="4" rx="1" fill="#7A5233" />
            <rect x="9" y="13" width="6" height="18" rx="1" fill="#3B5B8C" />
            <rect x="16" y="10" width="7" height="21" rx="1" fill="#8C3B3B" />
            <rect x="24" y="14" width="6" height="17" rx="1" fill="#3E6B52" />

            <!-- Mini library facade -->
            <g transform="translate(104, 4)">
                <polygon points="20,1 2,10 38,10" fill="#FFFDF7" stroke="#C89B3C" stroke-width="1.2" stroke-linejoin="round" />
                <circle cx="20" cy="6.5" r="2" fill="#C89B3C" />
                <rect x="4" y="10" width="32" height="2.2" fill="#A67C2E" />
                <rect x="6" y="12.2" width="28" height="15" fill="#F6EBCD" />
                <rect x="11" y="15" width="3" height="5" fill="#3B5B8C" />
                <rect x="18" y="14" width="3" height="6" fill="#8C3B3B" />
                <rect x="25" y="15" width="3" height="5" fill="#3E6B52" />
                <rect x="11" y="21" width="3" height="5" fill="#8C3B3B" />
                <rect x="18" y="21" width="3" height="5" fill="#3B5B8C" />
                <rect x="25" y="21" width="3" height="5" fill="#B57B38" />
                <rect x="6" y="12.2" width="3.2" height="15" fill="#FFFDF7" stroke="#C89B3C" stroke-width="0.9" />
                <rect x="14.5" y="12.2" width="3.2" height="15" fill="#FFFDF7" stroke="#C89B3C" stroke-width="0.9" />
                <rect x="22.3" y="12.2" width="3.2" height="15" fill="#FFFDF7" stroke="#C89B3C" stroke-width="0.9" />
                <rect x="30.8" y="12.2" width="3.2" height="15" fill="#FFFDF7" stroke="#C89B3C" stroke-width="0.9" />
                <rect x="3" y="27.2" width="34" height="2.5" rx="0.6" fill="#A67C2E" />
                <rect x="1" y="29.7" width="38" height="2.8" rx="0.8" fill="#7A5233" />
            </g>

            <!-- Arcs -->
            <path d="M40 18 Q74 4 106 18" fill="none" stroke="#C89B3C" stroke-width="1.1" stroke-dasharray="3 3" class="archivist-anim-arc" />
            <path d="M106 25 Q74 37 40 25" fill="none" stroke="#3B5B8C" stroke-width="1.1" stroke-dasharray="3 3" class="archivist-anim-arc" />

            <!-- Flying volumes -->
            <g transform="translate(38, 17)">
                <rect x="-4" y="-6" width="8" height="11" rx="1" fill="#8C3B3B" stroke="#E6C36A" stroke-width="0.7" class="archivist-anim-cloud" />
            </g>
            <g transform="translate(38, 21)">
                <rect x="-4" y="-6" width="8" height="11" rx="1" fill="#3B5B8C" stroke="#E6C36A" stroke-width="0.7" class="archivist-anim-shelf" />
            </g>

            <!-- Brass loupe -->
            <g transform="translate(74, 21)">
                <g class="archivist-anim-loupe">
                    <circle cx="0" cy="-2" r="7" fill="#FBF6EA" fill-opacity="0.75" stroke="#A67C2E" stroke-width="1.8" />
                    <line x1="5" y1="3" x2="11" y2="9" stroke="#A67C2E" stroke-width="2.4" stroke-linecap="round" />
                </g>
            </g>
        </svg>
    `;
}

/**
 * Renders a compact non-blocking archivist sync banner.
 * @param {{ phase?: 'library'|'positions'|'done'|'error', title?: string, detail?: string, progress?: number, visible?: boolean }} opts
 */
export function renderArchivistBanner(opts = {}) {
    if (!opts.visible) return '';
    const phase = opts.phase || 'library';
    const pct = Math.max(0, Math.min(100, Number(opts.progress ?? (phase === 'done' ? 100 : phase === 'positions' ? 75 : 38))));
    const modClass = phase === 'done' ? 'archivist-banner--done' : phase === 'error' ? 'archivist-banner--error' : '';

    return `
        <div class="archivist-banner ${modClass}" role="status" aria-live="polite">
            ${renderPhaseSVG(phase)}
            <div class="archivist-banner__info">
                <div class="archivist-banner__title">${escapeHtml(opts.title || 'Архивариус сверяет книжную полку и Библиотеку…')}</div>
                ${opts.detail ? `<div class="archivist-banner__detail">${escapeHtml(opts.detail)}</div>` : ''}
                <div class="archivist-progress">
                    <div class="archivist-progress__fill" style="width: ${pct}%;"></div>
                </div>
            </div>
        </div>
    `;
}

/**
 * Renders a compact 16x16 flipping-book SVG icon for the header sync button.
 * @param {boolean} active
 */
export function renderArchivistMiniIcon(active = false) {
    return `
        <svg viewBox="0 0 18 18" class="archivist-mini-book" aria-hidden="true">
            <rect x="2" y="3" width="6.5" height="12" rx="1" fill="none" stroke="currentColor" stroke-width="1.3" />
            <rect x="9.5" y="3" width="6.5" height="12" rx="1" fill="none" stroke="currentColor" stroke-width="1.3" />
            ${active ? '<rect x="9.5" y="3" width="6.5" height="12" rx="1" fill="#E6C36A" fill-opacity="0.45" class="archivist-anim-mini" />' : ''}
        </svg>
    `;
}

function phaseSubtitle(phase) {
    switch (phase) {
        case 'positions':
            return 'Сверка закладок • Хроника прочитанного';
        case 'done':
            return 'Собрание выверено • Архив обновлён';
        case 'error':
            return 'Заминка архивариуса • Проверьте соединение';
        default:
            return 'Наполнение библиотеки • Извлечение вековых фолиантов';
    }
}

function phaseFooterNote(phase) {
    switch (phase) {
        case 'done':
            return 'Собрание сформировано • Можно приступать к чтению';
        case 'error':
            return 'Синхронизация прервана • Подробности в журнале архива';
        default:
            return 'Собрание формируется • Пожалуйста, подождите';
    }
}

function sanitizeOverlayText(str) {
    return String(str ?? '')
        .replace(/Google\s*Drive/gi, 'облачный архив')
        .replace(/Google\s*Диск[ауе]?/gi, 'облачный архив');
}

function renderCornerFiligree(posClass) {
    return `
        <svg viewBox="0 0 44 44" class="sync-showcase__corner sync-showcase__corner--${posClass}" aria-hidden="true">
            <path d="M3 41 V11 Q3 3 11 3 H41" fill="none" stroke="#D7A75B" stroke-width="1.5" opacity="0.85" />
            <path d="M8 34 V14 Q8 8 14 8 H34" fill="none" stroke="#D7A75B" stroke-width="1" opacity="0.55" />
            <circle cx="11" cy="11" r="2.2" fill="#E9C37B" />
            <path d="M16 4 Q18 11 11 16 Q4 18 4 16" fill="none" stroke="#D7A75B" stroke-width="1" opacity="0.6" />
        </svg>
    `;
}

function renderHourglassSVG(isActive, pct = 36) {
    const ratio = Math.max(0.08, Math.min(0.95, pct / 100));
    const topScale = (1.05 - ratio * 0.72).toFixed(3);
    const botScale = (0.38 + ratio * 0.68).toFixed(3);
    return `
        <svg viewBox="0 0 64 88" class="sync-hourglass ${isActive ? 'sync-hourglass--active' : ''}" aria-hidden="true">
            <defs>
                <linearGradient id="hg-brass" x1="0" y1="0" x2="1" y2="0">
                    <stop offset="0%" stop-color="#8A5E2A" />
                    <stop offset="45%" stop-color="#EBC57B" />
                    <stop offset="100%" stop-color="#7B5021" />
                </linearGradient>
                <linearGradient id="hg-sand" x1="0" y1="0" x2="0" y2="1">
                    <stop offset="0%" stop-color="#F7DC94" />
                    <stop offset="100%" stop-color="#C88E38" />
                </linearGradient>
            </defs>
            <!-- Top & Bottom brass caps -->
            <rect x="10" y="6" width="44" height="6" rx="2" fill="url(#hg-brass)" />
            <rect x="14" y="12" width="36" height="3" rx="1" fill="#A67434" />
            <rect x="14" y="73" width="36" height="3" rx="1" fill="#A67434" />
            <rect x="10" y="76" width="44" height="6" rx="2" fill="url(#hg-brass)" />
            <!-- Side pillars -->
            <rect x="15" y="15" width="2.6" height="58" fill="url(#hg-brass)" opacity="0.85" />
            <rect x="46.4" y="15" width="2.6" height="58" fill="url(#hg-brass)" opacity="0.85" />
            <!-- Glass bulbs -->
            <path d="M20 15 H44 C44 30 35 38 33 44 C35 50 44 58 44 73 H20 C20 58 29 50 31 44 C29 38 20 30 20 15 Z"
                  fill="rgba(255, 236, 194, 0.08)" stroke="#DFB56C" stroke-width="1.3" />
            <!-- Upper sand -->
            <g class="sync-hourglass__top-wrap" transform="translate(32, 41) scale(${topScale}) translate(-32, -41)">
                <path d="M23 23 H41 C40 31 34.5 36.5 32 41 C29.5 36.5 24 31 23 23 Z" fill="url(#hg-sand)" opacity="0.92" class="sync-hourglass__top-sand" />
            </g>
            <!-- Falling sand stream -->
            <line x1="32" y1="42" x2="32" y2="69" stroke="#F5D587" stroke-width="1.6" stroke-dasharray="3 3" class="sync-hourglass__stream" ${isActive ? '' : 'style="display:none"'} />
            <!-- Lower sand pile -->
            <g class="sync-hourglass__bottom-wrap" transform="translate(32, 72) scale(${botScale}) translate(-32, -72)">
                <path d="M22 72 C24 63 29 59 32 58 C35 59 40 63 42 72 Z" fill="url(#hg-sand)" opacity="0.95" class="sync-hourglass__bottom-sand" />
            </g>
            <!-- Glass highlight -->
            <path d="M23 19 C23 26 26 32 29 37" fill="none" stroke="#FFF6DF" stroke-width="1.2" stroke-linecap="round" opacity="0.45" />
            <path d="M23 68 C23 62 25 57 28 52" fill="none" stroke="#FFF6DF" stroke-width="1.1" stroke-linecap="round" opacity="0.35" />
        </svg>
    `;
}

function renderChronometerStages(phase) {
    const step = phase === 'done' ? 3 : phase === 'positions' ? 2 : 1;
    const stages = [
        { idx: 1, label: 'I · Каталог' },
        { idx: 2, label: 'II · Фолианты' },
        { idx: 3, label: 'III · Хроника' },
    ];
    return `
        <div class="sync-showcase__chronometer" aria-hidden="true">
            ${stages
                .map((st, i) => {
                    const cls =
                        st.idx < step
                            ? 'sync-chrono__step sync-chrono__step--done'
                            : st.idx === step
                              ? 'sync-chrono__step sync-chrono__step--active'
                              : 'sync-chrono__step';
                    const lineCls = st.idx < step ? 'sync-chrono__line sync-chrono__line--done' : 'sync-chrono__line';
                    return `
                        ${i > 0 ? `<span class="${lineCls}"></span>` : ''}
                        <span class="${cls}">
                            <span class="sync-chrono__bead"></span>
                            <span class="sync-chrono__label">${st.label}</span>
                        </span>
                    `;
                })
                .join('')}
        </div>
    `;
}

/**
 * Renders the central "Приобщение к знаниям" showcase overlay shown over the bookshelf during sync.
 * @param {{ phase?: 'library'|'positions'|'done'|'error', title?: string, detail?: string, progress?: number, visible?: boolean }} opts
 */
export function renderSyncShowcaseOverlay(opts = {}) {
    if (!opts.visible) return '';
    const phase = opts.phase || 'library';
    const isActive = phase !== 'done' && phase !== 'error';
    const pct = Math.max(0, Math.min(100, Number(opts.progress ?? (phase === 'done' ? 100 : phase === 'positions' ? 76 : 36))));
    const leftText = sanitizeOverlayText(opts.title || 'Архивариус сверяет полку и облачный архив…');
    const rightText = sanitizeOverlayText(
        opts.detail || (phase === 'positions' ? 'Сверка позиций чтения и закладок' : 'Идёт каталогизация и пробуждение серий')
    );
    const btnLabel = isActive ? 'Продолжить в фоновом режиме' : 'Закрыть';

    return `
        <div class="sync-showcase-backdrop" role="dialog" aria-modal="false" aria-label="Синхронизация библиотеки">
            <div class="sync-showcase sync-showcase--${escapeHtml(phase)}">
                ${renderCornerFiligree('tl')}
                ${renderCornerFiligree('tr')}
                ${renderCornerFiligree('bl')}
                ${renderCornerFiligree('br')}

                <div class="sync-showcase__crest" aria-hidden="true">
                    <svg viewBox="0 0 140 54" class="sync-showcase__gears">
                        <g transform="translate(70, 32)" class="${isActive ? 'sync-anim-spin-slow' : ''}">
                            <circle r="18" fill="none" stroke="#D8A759" stroke-width="1.6" stroke-dasharray="4 3" />
                            <circle r="12" fill="none" stroke="#F0CC86" stroke-width="1" opacity="0.7" />
                            <ellipse rx="16" ry="6" fill="none" stroke="#E5B96D" stroke-width="1.1" transform="rotate(28)" />
                            <ellipse rx="16" ry="6" fill="none" stroke="#E5B96D" stroke-width="1.1" transform="rotate(-28)" />
                            <circle r="3" fill="#F6DC9D" />
                        </g>
                        <g transform="translate(36, 39)" class="${isActive ? 'sync-anim-spin-rev' : ''}">
                            <circle r="11" fill="none" stroke="#B6833E" stroke-width="2.2" stroke-dasharray="3 2.5" />
                            <circle r="5" fill="#2A1A11" stroke="#D8A759" stroke-width="1.2" />
                        </g>
                        <g transform="translate(104, 39)" class="${isActive ? 'sync-anim-spin-rev' : ''}">
                            <circle r="11" fill="none" stroke="#B6833E" stroke-width="2.2" stroke-dasharray="3 2.5" />
                            <circle r="5" fill="#2A1A11" stroke="#D8A759" stroke-width="1.2" />
                        </g>
                    </svg>
                </div>

                <div class="sync-showcase__ribbon">
                    <span class="sync-showcase__title">ПРИОБЩЕНИЕ К ЗНАНИЯМ</span>
                </div>
                <div class="sync-showcase__subtitle">${escapeHtml(phaseSubtitle(phase))}</div>

                <div class="sync-showcase__stage">
                    <div class="sync-showcase__artwork"></div>
                    <svg viewBox="0 0 760 424" preserveAspectRatio="xMidYMid slice" class="sync-showcase__fx" aria-hidden="true">
                        <defs>
                            <path id="sync-magic-wave" d="M 176 312 C 235 256, 315 266, 385 305 C 455 344, 548 302, 560 206 C 570 132, 482 86, 392 96 C 350 101, 325 120, 308 144" />
                            <radialGradient id="sync-book-aura" cx="50%" cy="50%" r="50%">
                                <stop offset="0%" stop-color="#FFE29A" stop-opacity="0.6" />
                                <stop offset="100%" stop-color="#FFE29A" stop-opacity="0" />
                            </radialGradient>
                        </defs>
                        <!-- Subtle rotating celestial halo -->
                        <g transform="translate(134, 116)" class="${isActive ? 'sync-anim-spin-slow' : ''}">
                            <circle r="102" fill="none" stroke="#F1CB7E" stroke-width="1.3" stroke-dasharray="9 7" opacity="0.52" />
                            <circle r="84" fill="none" stroke="#E5B562" stroke-width="0.9" opacity="0.34" />
                        </g>
                        <!-- Warm brown leather books gliding along the golden magic wave -->
                        <g class="sync-showcase__fx-active" ${isActive ? '' : 'style="display:none"'}>
                            <g opacity="0">
                                <animateMotion dur="5.4s" begin="0s" repeatCount="indefinite" rotate="auto">
                                    <mpath href="#sync-magic-wave" />
                                </animateMotion>
                                <animate attributeName="opacity" values="0;0.96;1;0.96;0" keyTimes="0;0.12;0.5;0.86;1" dur="5.4s" begin="0s" repeatCount="indefinite" />
                                <circle r="24" fill="url(#sync-book-aura)" />
                                <rect x="-12" y="-15" width="24" height="30" rx="3" fill="#5A331C" stroke="#F3CF7E" stroke-width="1.4" />
                                <line x1="-7.5" y1="-12.5" x2="-7.5" y2="12.5" stroke="#E7B86A" stroke-width="1.8" opacity="0.82" />
                                <line x1="9.5" y1="-12" x2="9.5" y2="12" stroke="#F6DFB0" stroke-width="2" opacity="0.88" />
                            </g>
                            <g opacity="0">
                                <animateMotion dur="5.4s" begin="-1.8s" repeatCount="indefinite" rotate="auto">
                                    <mpath href="#sync-magic-wave" />
                                </animateMotion>
                                <animate attributeName="opacity" values="0;0.96;1;0.96;0" keyTimes="0;0.12;0.5;0.86;1" dur="5.4s" begin="-1.8s" repeatCount="indefinite" />
                                <circle r="24" fill="url(#sync-book-aura)" />
                                <rect x="-12" y="-15" width="24" height="30" rx="3" fill="#6E3F22" stroke="#F3CF7E" stroke-width="1.4" />
                                <line x1="-7.5" y1="-12.5" x2="-7.5" y2="12.5" stroke="#E7B86A" stroke-width="1.8" opacity="0.82" />
                                <line x1="9.5" y1="-12" x2="9.5" y2="12" stroke="#F6DFB0" stroke-width="2" opacity="0.88" />
                            </g>
                            <g opacity="0">
                                <animateMotion dur="5.4s" begin="-3.6s" repeatCount="indefinite" rotate="auto">
                                    <mpath href="#sync-magic-wave" />
                                </animateMotion>
                                <animate attributeName="opacity" values="0;0.96;1;0.96;0" keyTimes="0;0.12;0.5;0.86;1" dur="5.4s" begin="-3.6s" repeatCount="indefinite" />
                                <circle r="24" fill="url(#sync-book-aura)" />
                                <rect x="-12" y="-15" width="24" height="30" rx="3" fill="#5A331C" stroke="#F3CF7E" stroke-width="1.4" />
                                <line x1="-7.5" y1="-12.5" x2="-7.5" y2="12.5" stroke="#E7B86A" stroke-width="1.8" opacity="0.82" />
                                <line x1="9.5" y1="-12" x2="9.5" y2="12" stroke="#F6DFB0" stroke-width="2" opacity="0.88" />
                            </g>
                            <circle cx="258" cy="272" r="3" fill="#FFE7A3" class="sync-spark sync-spark--1" />
                            <circle cx="436" cy="320" r="3.4" fill="#FFE7A3" class="sync-spark sync-spark--2" />
                            <circle cx="556" cy="224" r="2.8" fill="#FFE7A3" class="sync-spark sync-spark--3" />
                            <circle cx="496" cy="120" r="2.6" fill="#F3C66E" class="sync-spark sync-spark--2" />
                            <circle cx="394" cy="96" r="3" fill="#FFE7A3" class="sync-spark sync-spark--1" />
                        </g>
                    </svg>
                </div>

                <div class="sync-showcase__status">
                    <div class="sync-showcase__col sync-showcase__col--left">
                        <div class="sync-showcase__poetic">Переплёт за переплётом…</div>
                        <div class="sync-showcase__msg sync-showcase__msg--left">${escapeHtml(leftText)}</div>
                    </div>
                    <div class="sync-showcase__hourglass-wrap">
                        ${renderHourglassSVG(isActive, pct)}
                    </div>
                    <div class="sync-showcase__col sync-showcase__col--right">
                        <div class="sync-showcase__poetic sync-showcase__poetic--right">${phase === 'positions' ? 'Строка за строкой…' : 'Фолиант за фолиантом…'}</div>
                        <div class="sync-showcase__msg sync-showcase__msg--right">${escapeHtml(rightText)}</div>
                    </div>
                </div>

                <div class="sync-showcase__progress-wrap">
                    <div class="sync-showcase__bar-row">
                        <div class="sync-showcase__bar" role="progressbar" aria-valuemin="0" aria-valuemax="100" aria-valuenow="${Math.round(pct)}">
                            <div class="sync-showcase__bar-fill" style="width: ${pct}%;"></div>
                        </div>
                        <span class="sync-showcase__pct">${Math.round(pct)}%</span>
                    </div>
                    <div class="sync-showcase__chronometer-slot" data-phase="${escapeHtml(phase)}">
                        ${renderChronometerStages(phase)}
                    </div>
                    <div class="sync-showcase__footer-note">${escapeHtml(phaseFooterNote(phase))}</div>
                </div>

                <div class="sync-showcase__actions">
                    <button type="button" id="sync-overlay-bg-btn" class="sync-showcase__bg-btn">${escapeHtml(btnLabel)}</button>
                </div>
            </div>
        </div>
    `;
}

/**
 * Updates an already-mounted sync showcase overlay in-place without restarting CSS/SVG animations.
 * @param {HTMLElement} container
 * @param {{ phase?: 'library'|'positions'|'done'|'error', title?: string, detail?: string, progress?: number, visible?: boolean }} opts
 * @returns {boolean}
 */
export function patchSyncShowcaseOverlay(container, opts = {}) {
    if (!container || !opts.visible) return false;
    const showcase = container.querySelector('.sync-showcase');
    if (!showcase) return false;

    const phase = opts.phase || 'library';
    const isActive = phase !== 'done' && phase !== 'error';
    const pct = Math.max(0, Math.min(100, Number(opts.progress ?? (phase === 'done' ? 100 : phase === 'positions' ? 76 : 36))));
    const ratio = Math.max(0.08, Math.min(0.95, pct / 100));
    const topScale = (1.05 - ratio * 0.72).toFixed(3);
    const botScale = (0.38 + ratio * 0.68).toFixed(3);

    showcase.className = `sync-showcase sync-showcase--${phase}`;

    const subtitleEl = showcase.querySelector('.sync-showcase__subtitle');
    if (subtitleEl) subtitleEl.textContent = phaseSubtitle(phase);

    const leftMsg = showcase.querySelector('.sync-showcase__msg--left');
    if (leftMsg) leftMsg.textContent = sanitizeOverlayText(opts.title || 'Архивариус сверяет полку и облачный архив…');

    const rightPoetic = showcase.querySelector('.sync-showcase__poetic--right');
    if (rightPoetic) rightPoetic.textContent = phase === 'positions' ? 'Строка за строкой…' : 'Фолиант за фолиантом…';

    const rightMsg = showcase.querySelector('.sync-showcase__msg--right');
    if (rightMsg) {
        rightMsg.textContent = sanitizeOverlayText(
            opts.detail || (phase === 'positions' ? 'Сверка позиций чтения и закладок' : 'Идёт каталогизация и пробуждение серий')
        );
    }

    const footerEl = showcase.querySelector('.sync-showcase__footer-note');
    if (footerEl) footerEl.textContent = phaseFooterNote(phase);

    const bgBtn = showcase.querySelector('#sync-overlay-bg-btn');
    if (bgBtn) bgBtn.textContent = isActive ? 'Продолжить в фоновом режиме' : 'Закрыть';

    const hg = showcase.querySelector('.sync-hourglass');
    if (hg) hg.classList.toggle('sync-hourglass--active', isActive);

    const topWrap = showcase.querySelector('.sync-hourglass__top-wrap');
    if (topWrap) topWrap.setAttribute('transform', `translate(32, 41) scale(${topScale}) translate(-32, -41)`);

    const botWrap = showcase.querySelector('.sync-hourglass__bottom-wrap');
    if (botWrap) botWrap.setAttribute('transform', `translate(32, 72) scale(${botScale}) translate(-32, -72)`);

    const stream = showcase.querySelector('.sync-hourglass__stream');
    if (stream) stream.style.display = isActive ? '' : 'none';

    const fxActive = showcase.querySelector('.sync-showcase__fx-active');
    if (fxActive) fxActive.style.display = isActive ? '' : 'none';

    const bar = showcase.querySelector('.sync-showcase__bar');
    if (bar) bar.setAttribute('aria-valuenow', String(Math.round(pct)));

    const barFill = showcase.querySelector('.sync-showcase__bar-fill');
    if (barFill) barFill.style.width = `${pct}%`;

    const pctEl = showcase.querySelector('.sync-showcase__pct');
    if (pctEl) pctEl.textContent = `${Math.round(pct)}%`;

    const chronoSlot = showcase.querySelector('.sync-showcase__chronometer-slot');
    if (chronoSlot && chronoSlot.dataset.phase !== phase) {
        chronoSlot.dataset.phase = phase;
        chronoSlot.innerHTML = renderChronometerStages(phase);
    }

    return true;
}
