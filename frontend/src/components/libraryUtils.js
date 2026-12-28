import { state } from '../state.js';
import seriesFlourishLeft from '../assets/images/series-flourish-left.png';
import seriesFlourishRight from '../assets/images/series-flourish-right.png';
import {
    normalizeSeriesKey,
    getBookDisplayTitle,
    getBookSeriesName,
    getBookSeriesNum,
} from '../libraryCatalog.js';

export function computeShelfCols(mainWidth, fallbackCols = 5) {
    if (!mainWidth || mainWidth <= 0) return fallbackCols;
    // Bookcase max-width is 1040px (with walnut side pillars); card 146px + gap 22px = 168px
    const effective = Math.min(1040, Math.max(280, mainWidth - 56));
    return Math.max(2, Math.min(6, Math.floor((effective - 64 + 22) / 168)));
}

export function renderPlaqueVignetteSVG(side) {
    const src = side === 'left' ? seriesFlourishLeft : seriesFlourishRight;
    return `<img class="shelf-plaque__flourish shelf-plaque__flourish--${side}" src="${src}" alt="" aria-hidden="true" />`;
}

export function getBookLayerFor(book) {
    if (!book || !state.bookLayers) return null;
    if (state.bookLayers[book.id]) return state.bookLayers[book.id];
    const h = String(book.fileHash || '').trim().toLowerCase();
    if (h && state.bookLayers[`hash:${h}`]) return state.bookLayers[`hash:${h}`];
    return null;
}

export function isEpubBook(book) {
    if (!book) return false;
    const fmt = String(book.format || '').trim().toLowerCase();
    if (fmt === 'epub' || fmt === '.epub') return true;
    const name = String(book.filename || book.filePath || '').trim().toLowerCase();
    return name.endsWith('.epub');
}

export function describeBookLayerStatus(layer) {
    if (!layer || !layer.status) {
        return { text: 'Не подключён', cls: '', cardTitle: '' };
    }
    const count = Number(layer.entriesCount || 0);
    switch (layer.status) {
        case 'ready':
            return {
                text: count > 0 ? `✓ Готов (${count})` : '✓ Готов',
                cls: 'ready',
                cardTitle: `Английский в контексте: готов (${count})`,
            };
        case 'queued':
            return {
                text: '◷ В очереди',
                cls: 'queued',
                cardTitle: 'Английский в контексте: в очереди (ожидает LM Studio)',
            };
        case 'generating':
            return {
                text: '◌ Генерация…',
                cls: 'generating',
                cardTitle: 'Английский в контексте: генерация…',
            };
        case 'error':
            return {
                text: '! Ошибка',
                cls: 'error',
                cardTitle: 'Английский в контексте: ошибка генерации',
            };
        default:
            return { text: layer.status, cls: '', cardTitle: 'Английский в контексте' };
    }
}

export function renderBookCoverHtml(b, imgClass) {
    if (b.coverUrl) {
        return `<img class="${imgClass}" src="${escapeAttr(b.coverUrl)}" alt="${escapeAttr(b.title)}" decoding="async"/>`;
    }
    const variant = Math.abs(Number(b.id || 0)) % 6;
    return `
        <div class="book-cover-placeholder book-cover-placeholder--v${variant}">
            <span class="book-cover-placeholder__title">${escapeHtml(b.title)}</span>
        </div>
    `;
}

export function formatBookCaption(book, captionFormat) {
    const title = escapeHtml(getBookDisplayTitle(book));
    const hasSeries = Boolean(normalizeSeriesKey(getBookSeriesName(book)));
    const idx = getBookSeriesNum(book);

    if (!hasSeries || idx <= 0) {
        return `<span class="book-caption__title">${title}</span>`;
    }

    if (captionFormat === 'suffix') {
        return `<span class="book-caption__title">${title} <span class="book-caption__num">(#${idx})</span></span>`;
    }

    return `<span class="book-caption__num book-caption__num--block">#${idx}</span><span class="book-caption__title">${title}</span>`;
}

export function renderEmptyState(isLibraryEmpty) {
    if (!isLibraryEmpty) {
        const hasTags = (state.selectedTagKeys?.size || 0) + (state.excludedTagKeys?.size || 0) > 0;
        return `
            <div class="empty-state">
                <p class="empty-state__title">Ничего не найдено</p>
                <p class="empty-state__desc">Попробуйте изменить поисковый запрос, выбранные теги или исключения.</p>
                ${hasTags ? `<button type="button" id="empty-reset-tags-btn" class="btn btn--primary">Сбросить теги</button>` : ''}
            </div>
        `;
    }
    return `
        <div class="empty-state">
            <div class="empty-state__icon">📖</div>
            <p class="empty-state__title">Библиотека пока пуста</p>
            <p class="empty-state__desc">Перетащите сюда файлы <strong>.fb2.zip</strong>, <strong>.fb2</strong> или <strong>.epub</strong> либо нажмите кнопку ниже.</p>
            <button id="empty-add-btn" class="btn btn--primary">Выбрать книги</button>
        </div>
    `;
}

export function pluralizeBooks(n) {
    const mod10 = n % 10;
    const mod100 = n % 100;
    if (mod10 === 1 && mod100 !== 11) return 'книга';
    if (mod10 >= 2 && mod10 <= 4 && (mod100 < 10 || mod100 >= 20)) return 'книги';
    return 'книг';
}

export function chunkArray(arr, size) {
    const step = Math.max(1, size);
    const res = [];
    for (let i = 0; i < arr.length; i += step) {
        res.push(arr.slice(i, i + step));
    }
    return res;
}

export function stripBookExt(name) {
    return String(name || '').replace(/\.(fb2\.zip|fb2|epub)$/i, '');
}

export function escapeHtml(str) {
    return String(str || '')
        .replace(/&/g, '&amp;')
        .replace(/</g, '&lt;')
        .replace(/>/g, '&gt;')
        .replace(/"/g, '&quot;');
}

export function escapeAttr(str) {
    return escapeHtml(str).replace(/'/g, '&#39;');
}

export function renderBookEnrichmentHtml(book) {
    if (!book) return '';
    const desc = String(book.descriptionRu || '').trim();
    const genres = Array.isArray(book.catalogGenres) ? Array.from(new Set(book.catalogGenres.filter(Boolean).map(translateGenreRu))) : [];
    const tags = Array.isArray(book.tagsRu) ? book.tagsRu.filter(Boolean) : [];
    const tones = Array.isArray(book.settingToneRu) ? book.settingToneRu.filter(Boolean) : [];
    const codeCheck = decodeEscapedUnicode(String(book.codeCheck || '').trim());
    const sverka = decodeEscapedUnicode(String(book.sverka || '').trim());

    const isOk = (v) => !v || /^(ок|ok)\.?$/i.test(v);
    const auditParts = [];
    if (!isOk(codeCheck)) auditParts.push(`Метаданные: ${codeCheck}`);
    if (!isOk(sverka)) auditParts.push(`Сверка: ${sverka}`);

    const chips = [
        ...genres.map((g) => `<button type="button" class="book-modal__chip book-modal__chip--genre" data-catalog-filter="${escapeAttr(g)}" title="Фильтровать по жанру">${escapeHtml(g)}</button>`),
        ...tags.map((t) => `<button type="button" class="book-modal__chip book-modal__chip--tag" data-catalog-filter="${escapeAttr(t)}" title="Фильтровать по тегу">#${escapeHtml(t)}</button>`),
        ...tones.map((t) => `<button type="button" class="book-modal__chip book-modal__chip--tone" data-catalog-filter="${escapeAttr(t)}" title="Фильтровать по сеттингу/тону">${escapeHtml(t)}</button>`),
    ];

    const parts = [];
    if (desc) {
        parts.push(`<p class="book-modal__desc">${escapeHtml(desc)}</p>`);
    }
    if (chips.length > 0) {
        parts.push(`<div class="book-modal__chips">${chips.join('')}</div>`);
    }
    if (auditParts.length > 0) {
        parts.push(`<div class="book-modal__audit" title="Заметка архивариуса">${escapeHtml(auditParts.join(' · '))}</div>`);
    }
    return parts.join('');
}

export function decodeEscapedUnicode(str) {
    const s = String(str || '');
    if (!/\\u[0-9a-fA-F]{4}/i.test(s)) return s;
    return s.replace(/\\u([0-9a-fA-F]{4})/gi, (_, hex) => String.fromCharCode(parseInt(hex, 16)));
}

const FB2_GENRE_RU = {
    boyar_anime: 'бояръ-аниме',
    'boyar-anime': 'бояръ-аниме',
    popadancy: 'попаданцы',
    popadanc: 'попаданцы',
    network_literature: 'сетевая литература',
    sf: 'научная фантастика',
    sf_etc: 'фантастика',
    sf_fantasy: 'фэнтези',
    sf_heroic: 'героическая фантастика',
    sf_action: 'боевая фантастика',
    sf_space: 'космическая фантастика',
    sf_litrpg: 'ЛитРПГ',
    litrpg: 'ЛитРПГ',
    realrpg: 'РеалРПГ',
    sf_cyberpunk: 'киберпанк',
    sf_postapocalyptic: 'постапокалипсис',
    sf_social: 'социальная фантастика',
    sf_history: 'альтернативная история',
    sf_mystic: 'мистика',
    sf_horror: 'ужасы',
    sf_humor: 'юмористическая фантастика',
    detective: 'детектив',
    det_action: 'боевик',
    det_classic: 'классический детектив',
    det_history: 'исторический детектив',
    det_irony: 'иронический детектив',
    thriller: 'триллер',
    adventure: 'приключения',
    adv_history: 'исторические приключения',
    love_sf: 'любовная фантастика',
    love_contemporary: 'современный любовный роман',
    love_history: 'исторический любовный роман',
    prose_classic: 'классическая проза',
    prose_contemporary: 'современная проза',
    prose_rus_classic: 'русская классика',
    prose_history: 'историческая проза',
    prose_military: 'военная проза',
    humor: 'юмор',
    humor_fantasy: 'юмористическое фэнтези',
    fantasy: 'фэнтези',
    fantasy_action: 'боевое фэнтези',
    sf_technofantasy: 'технофэнтези',
    sf_fantasy_city: 'городское фэнтези',
    urban_fantasy: 'городское фэнтези',
    popadancy_v_magicheskie_miry: 'попаданцы в магические миры',
    popadancy_vo_vremeni: 'попаданцы во времени',
    popadancy_v_kosmos: 'попаданцы в космос',
    heroic_fantasy: 'героическое фэнтези',
    everyday_fantasy: 'бытовое фэнтези',
    asian_fantasy: 'азиатское фэнтези',
    dark_fantasy: 'тёмное фэнтези',
    epic_fantasy: 'эпическое фэнтези',
    wuxia: 'уся',
    xianxia: 'сянься',
    modern_tale: 'современная сказка',
    magic_school: 'магическая академия',
    love_erotica: 'эротика',
    contemporary_romance: 'современный любовный роман',
    sci_fi: 'научная фантастика',
    child_adv: 'детские приключения',
    det_police: 'полицейский детектив',
    det_espionage: 'шпионский детектив',
    det_thriller: 'триллер',
    det_hard: 'крутой детектив',
    adv_geo: 'путешествия и география',
    adv_maritime: 'морские приключения',
    love_short: 'короткий любовный роман',
    love_detective: 'любовный детектив',
    other: 'прочее',
};

export function translateGenreRu(raw) {
    const s = String(raw || '').trim();
    if (!s) return '';
    const key = s.toLowerCase().replace(/[\s-]+/g, '_');
    return FB2_GENRE_RU[key] || FB2_GENRE_RU[s.toLowerCase()] || s;
}
