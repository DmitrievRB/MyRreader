import test from 'node:test';
import assert from 'node:assert/strict';

import {
    LOOKUP_MAX_QUERY_RUNES,
    buildMeaningViewState,
    buildWikipediaSearchUrl,
    computePopoverPosition,
    createLookupRequestGuard,
    normalizeLookupText,
} from './wordMeaningLogic.js';

class MiniStyle {
    constructor() {
        this._props = new Map();
    }
    setProperty(name, val) {
        this._props.set(name, String(val));
    }
    getPropertyValue(name) {
        return this._props.get(name) ?? '';
    }
}

class MiniEvent {
    constructor(type, target) {
        this.type = type;
        this.target = target;
        this.propagationStopped = false;
        this._path = [];
        let cur = target;
        while (cur) {
            this._path.push(cur);
            cur = cur.parentNode || null;
        }
    }
    stopPropagation() {
        this.propagationStopped = true;
    }
    composedPath() {
        return this._path.slice();
    }
}

class MiniElement {
    constructor(tagName = 'div', ownerDoc = null) {
        this.tagName = String(tagName).toUpperCase();
        this.ownerDocument = ownerDoc;
        this.parentNode = null;
        this.children = [];
        this.listeners = new Map();
        this.style = new MiniStyle();
        this.hidden = false;
        this.className = '';
        this.attributes = new Map();
        this._innerHTML = '';
        this.offsetWidth = 360;
        this.offsetHeight = 220;
    }
    setAttribute(name, val) {
        this.attributes.set(name, String(val));
    }
    getAttribute(name) {
        return this.attributes.get(name) ?? null;
    }
    appendChild(child) {
        if (child.parentNode) child.parentNode.removeChild(child);
        child.parentNode = this;
        this.children.push(child);
        return child;
    }
    removeChild(child) {
        const idx = this.children.indexOf(child);
        if (idx >= 0) {
            this.children.splice(idx, 1);
            child.parentNode = null;
        }
        return child;
    }
    remove() {
        if (this.parentNode) this.parentNode.removeChild(this);
    }
    contains(node) {
        let cur = node;
        while (cur) {
            if (cur === this) return true;
            cur = cur.parentNode || null;
        }
        return false;
    }
    getBoundingClientRect() {
        return { left: 0, top: 0, right: 1000, bottom: 800, width: 1000, height: 800 };
    }
    addEventListener(type, fn) {
        if (!this.listeners.has(type)) this.listeners.set(type, []);
        this.listeners.get(type).push(fn);
    }
    dispatchEvent(event) {
        const path = event.composedPath();
        for (const node of path) {
            if (event.propagationStopped) break;
            const handlers = node.listeners?.get(event.type);
            if (!handlers) continue;
            for (const fn of handlers) fn.call(node, event);
        }
        return !event.propagationStopped;
    }
    get innerHTML() {
        return this._innerHTML;
    }
    set innerHTML(html) {
        for (const c of this.children) c.parentNode = null;
        this.children = [];
        this._innerHTML = String(html || '');
        const tagRe = /<(button|div|span|p)\b([^>]*)>/gi;
        let m;
        while ((m = tagRe.exec(this._innerHTML)) !== null) {
            const child = new MiniElement(m[1], this.ownerDocument);
            const attrs = m[2] || '';
            const clsMatch = attrs.match(/\bclass="([^"]*)"/i);
            if (clsMatch) child.className = clsMatch[1];
            const dataRe = /\bdata-([a-z0-9-]+)="([^"]*)"/gi;
            let dm;
            while ((dm = dataRe.exec(attrs)) !== null) {
                child.attributes.set(`data-${dm[1]}`, dm[2]);
            }
            this.appendChild(child);
        }
    }
    querySelectorAll(selector) {
        const out = [];
        const walk = (node) => {
            for (const c of node.children) {
                if (selector.startsWith('.')) {
                    if (c.className.split(/\s+/).includes(selector.slice(1))) out.push(c);
                } else {
                    const attrMatch = selector.match(/^\[([a-z0-9-]+)(?:="([^"]*)")?\]$/i);
                    if (attrMatch) {
                        const v = c.attributes.get(attrMatch[1]);
                        if (v !== undefined && (attrMatch[2] === undefined || v === attrMatch[2])) {
                            out.push(c);
                        }
                    }
                }
                walk(c);
            }
        };
        walk(this);
        return out;
    }
    querySelector(selector) {
        return this.querySelectorAll(selector)[0] || null;
    }
}

function installMiniDom() {
    const doc = new MiniElement('#document', null);
    doc.createElement = (tag) => new MiniElement(tag, doc);
    const body = new MiniElement('body', doc);
    doc.appendChild(body);
    globalThis.document = doc;
    globalThis.requestAnimationFrame = (fn) => {
        if (typeof fn === 'function') fn();
        return 0;
    };
    return { doc, body };
}

const { createWordMeaningCard } = await import('./wordMeaningCard.js');

function flushMicrotasks() {
    return new Promise((resolve) => setTimeout(resolve, 0));
}

test('normalizeLookupText trims outer punctuation and enforces 120-rune limit', () => {
    const res = normalizeLookupText('  «Квантовая   механика»!  ');
    assert.equal(res.text, 'Квантовая механика');
    assert.equal(res.valid, true);
    assert.equal(res.tooLong, false);

    const empty = normalizeLookupText('   «...» — ');
    assert.equal(empty.valid, false);
    assert.equal(empty.length, 0);

    const exact = normalizeLookupText('я'.repeat(LOOKUP_MAX_QUERY_RUNES));
    assert.equal(exact.valid, true);
    assert.equal(exact.tooLong, false);

    const over = normalizeLookupText('я'.repeat(LOOKUP_MAX_QUERY_RUNES + 1));
    assert.equal(over.valid, false);
    assert.equal(over.tooLong, true);
});

test('buildMeaningViewState covers loading, standard/disambiguation/cache, not_found, and error', () => {
    const loading = buildMeaningViewState({ status: 'loading', query: 'Термин' });
    assert.equal(loading.status, 'loading');
    assert.equal(loading.title, 'Термин');

    const result = buildMeaningViewState({
        status: 'done',
        query: 'замок',
        result: {
            query: 'замок',
            title: 'Замок',
            description: 'Многозначный термин',
            extract: 'Замок — слово с несколькими значениями.',
            type: 'disambiguation',
            url: 'https://ru.wikipedia.org/wiki/%D0%97%D0%B0%D0%BC%D0%BE%D0%BA',
            fromCache: true,
        },
    });
    assert.equal(result.status, 'result');
    assert.equal(result.isDisambiguation, true);
    assert.equal(result.fromCache, true);
    assert.ok(result.copyText.includes('Замок — Многозначный термин'));
    assert.ok(result.copyText.includes('Замок — слово с несколькими значениями.'));

    const notFound = buildMeaningViewState({
        status: 'done',
        query: 'абвгдеёжз',
        result: { query: 'абвгдеёжз', type: 'not_found' },
    });
    assert.equal(notFound.status, 'not_found');
    assert.equal(notFound.message, 'Не найдено в русской Википедии');
    assert.equal(notFound.url, buildWikipediaSearchUrl('абвгдеёжз'));

    const offline = buildMeaningViewState({
        status: 'error',
        query: 'тест',
        error: new Error('dial tcp: lookup failed'),
        isOnline: false,
    });
    assert.equal(offline.status, 'error');
    assert.ok(offline.message.includes('офлайн'));
});

test('createLookupRequestGuard invalidates stale tokens on next() and invalidate()', () => {
    const g = createLookupRequestGuard();
    const t1 = g.next();
    assert.equal(g.isCurrent(t1), true);
    const t2 = g.next();
    assert.equal(g.isCurrent(t1), false);
    assert.equal(g.isCurrent(t2), true);
    g.invalidate();
    assert.equal(g.isCurrent(t2), false);
});

test('computePopoverPosition keeps card within container bounds', () => {
    const pos = computePopoverPosition(
        { left: 0, top: 0, right: 500, bottom: 400, width: 500, height: 400 },
        { left: 480, top: 380, right: 495, bottom: 395 },
        360,
        220
    );
    assert.ok(pos.left >= 10 && pos.left <= 500 - 360 - 10);
    assert.ok(pos.top >= 10 && pos.top <= 400 - 220 - 10);
});

test('wordMeaningCard renders states, copies, opens Wikipedia URL, and ignores stale responses', async () => {
    const { doc, body } = installMiniDom();
    const container = doc.createElement('div');
    body.appendChild(container);

    const resolvers = new Map();
    const copied = [];
    const openedUrls = [];
    let currentSettings = { backgroundColor: '#292622', textColor: '#C8B473', fontFamily: 'Georgia' };

    const card = createWordMeaningCard(container, {
        lookupWord: (q) =>
            new Promise((resolve, reject) => {
                resolvers.set(q, { resolve, reject });
            }),
        getBookSettings: () => currentSettings,
        onCopyText: (txt) => copied.push(txt),
        onOpenUrl: (url) => openedUrls.push(url),
    });

    // 1. Start first request, then supersede with second request before first settles.
    card.openForSelection({
        text: 'Первое',
        clientRect: { left: 100, top: 100, right: 160, bottom: 120 },
    });
    assert.equal(card.isOpen(), true);
    assert.ok(card.el.innerHTML.includes('Поиск в русской Википедии'));
    assert.equal(card.el.style.getPropertyValue('--wm-fg'), '#C8B473');

    card.openForSelection({
        text: 'Второе',
        clientRect: { left: 120, top: 120, right: 180, bottom: 140 },
    });

    // Resolve stale first request -> must NOT overwrite second loading/result state.
    resolvers.get('Первое').resolve({
        query: 'Первое',
        title: 'Устаревший ответ',
        extract: 'Не должно отображаться',
        type: 'standard',
        url: 'https://ru.wikipedia.org/wiki/Old',
    });
    await flushMicrotasks();
    assert.ok(!card.el.innerHTML.includes('Устаревший ответ'), 'stale lookup response must be ignored');

    // Resolve active second request with disambiguation + fromCache.
    resolvers.get('Второе').resolve({
        query: 'Второе',
        title: 'Второе значение',
        description: 'Тестовое описание',
        extract: 'Подробная выжимка статьи.',
        type: 'disambiguation',
        url: 'https://ru.wikipedia.org/wiki/Second',
        fromCache: true,
    });
    await flushMicrotasks();

    assert.ok(card.el.innerHTML.includes('Второе значение'));
    assert.ok(card.el.innerHTML.includes('Многозначный термин'));
    assert.ok(card.el.innerHTML.includes('из кэша'));

    const copyBtn = card.el.querySelector('[data-wm-copy]');
    const openBtn = card.el.querySelector('[data-wm-open]');
    assert.ok(copyBtn);
    assert.ok(openBtn);

    copyBtn.dispatchEvent(new MiniEvent('click', copyBtn));
    openBtn.dispatchEvent(new MiniEvent('click', openBtn));
    assert.equal(copied.length, 1);
    assert.ok(copied[0].includes('Второе значение — Тестовое описание'));
    assert.deepEqual(openedUrls, ['https://ru.wikipedia.org/wiki/Second']);

    // 2. Theme updates dynamically without hardcoded colors.
    currentSettings = { backgroundColor: '#F6EFE0', textColor: '#2B2116', fontFamily: 'Piazzolla' };
    card.refreshTheme();
    assert.equal(card.el.style.getPropertyValue('--wm-bg'), '#F6EFE0');
    assert.equal(card.el.style.getPropertyValue('--wm-fg'), '#2B2116');

    // 3. Closing before a pending lookup resolves ignores its late result.
    card.openForSelection({
        text: 'Третье',
        clientRect: { left: 100, top: 100, right: 160, bottom: 120 },
    });
    card.close(true);
    assert.equal(card.isOpen(), false);
    resolvers.get('Третье').resolve({
        query: 'Третье',
        title: 'Поздний ответ',
        extract: 'Не должен открыть карточку',
        type: 'standard',
    });
    await flushMicrotasks();
    assert.equal(card.isOpen(), false);
});
