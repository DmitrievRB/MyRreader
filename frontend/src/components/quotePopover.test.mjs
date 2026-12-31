import test from 'node:test';
import assert from 'node:assert/strict';

class MiniEvent {
    constructor(type, target) {
        this.type = type;
        this.target = target;
        this.bubbles = true;
        this.propagationStopped = false;
        this._path = [];
        let node = target;
        while (node) {
            this._path.push(node);
            node = node.parentNode || null;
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
        this.dataset = {};
        this.className = '';
        this.style = {};
        this.hidden = false;
        this.id = '';
        this.value = '';
        this.disabled = false;
        this.attributes = new Map();
        this._innerHTML = '';
        this.offsetWidth = 320;
        this.offsetHeight = 140;
    }
    setAttribute(name, val) {
        this.attributes.set(name, String(val));
        if (name === 'id') this.id = String(val);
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
        // Compute composedPath BEFORE handlers run (matches DOM spec when handler replaces innerHTML).
        const path = event.composedPath();
        for (const node of path) {
            if (event.propagationStopped) break;
            const handlers = node.listeners?.get(event.type);
            if (!handlers) continue;
            for (const fn of handlers) {
                fn.call(node, event);
            }
        }
        return !event.propagationStopped;
    }
    focus() {}
    select() {}
    get innerHTML() {
        return this._innerHTML;
    }
    set innerHTML(html) {
        // Detach existing subtree to faithfully reproduce real DOM behavior during innerHTML rewrite.
        for (const child of this.children) {
            child.parentNode = null;
        }
        this.children = [];
        this._innerHTML = String(html || '');
        this._parseControls(this._innerHTML);
    }
    _parseControls(html) {
        const tagRe = /<(button|input|textarea|div|span)\b([^>]*)>/gi;
        let m;
        while ((m = tagRe.exec(html)) !== null) {
            const tag = m[1];
            const attrs = m[2] || '';
            const child = new MiniElement(tag, this.ownerDocument);
            const idMatch = attrs.match(/\bid="([^"]*)"/i);
            if (idMatch) child.id = idMatch[1];
            const clsMatch = attrs.match(/\bclass="([^"]*)"/i);
            if (clsMatch) child.className = clsMatch[1];
            const valMatch = attrs.match(/\bvalue="([^"]*)"/i);
            if (valMatch) child.value = valMatch[1];
            const dataRe = /\bdata-([a-z0-9-]+)="([^"]*)"/gi;
            let dm;
            while ((dm = dataRe.exec(attrs)) !== null) {
                const camel = dm[1].replace(/-([a-z])/g, (_, c) => c.toUpperCase());
                child.dataset[camel] = dm[2];
                child.attributes.set(`data-${dm[1]}`, dm[2]);
            }
            this.appendChild(child);
        }
    }
    _matches(selector) {
        if (selector.startsWith('#')) return this.id === selector.slice(1);
        if (selector.startsWith('.')) return this.className.split(/\s+/).includes(selector.slice(1));
        const attrMatch = selector.match(/^\[([a-z0-9-]+)(?:="([^"]*)")?\]$/i);
        if (attrMatch) {
            const val = this.attributes.get(attrMatch[1]);
            if (val === undefined) return false;
            return attrMatch[2] === undefined || val === attrMatch[2];
        }
        return false;
    }
    querySelectorAll(selector) {
        const out = [];
        const walk = (node) => {
            for (const c of node.children) {
                if (c._matches(selector)) out.push(c);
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
    globalThis.requestAnimationFrame = () => 0;
    return { doc, body };
}

const { createQuotePopover } = await import('./quotePopover.js');
const { createVocabPopover } = await import('./vocabPopover.js');

function attachReaderDocumentClose(doc, popover, canvas, onClose) {
    const onDocumentClick = (e) => {
        const path = e.composedPath?.() || [];
        if (
            popover.isOpen() &&
            !popover.contains(e.target) &&
            !(popover.el && path.includes(popover.el)) &&
            e.target !== canvas
        ) {
            onClose();
        }
    };
    doc.addEventListener('click', onDocumentClick);
    return onDocumentClick;
}

test('quotePopover keeps open when clicking role buttons or В тег despite innerHTML replacement', () => {
    const { doc, body } = installMiniDom();
    const container = doc.createElement('div');
    const canvas = doc.createElement('canvas');
    body.appendChild(container);
    body.appendChild(canvas);

    let closedByOutside = 0;
    const popover = createQuotePopover(container, {
        getAvailableTags: () => [{ name: 'идея', normalizedName: 'идея', quoteCount: 1 }],
        onSubmitQuote: async () => {},
        onUpdateQuote: async () => {},
        onDeleteQuote: async () => {},
        onSubmitTagAnchor: async () => {},
        onCopyText: () => {},
        onClose: () => {},
    });

    attachReaderDocumentClose(doc, popover, canvas, () => {
        closedByOutside++;
        popover.close(true);
    });

    const selection = {
        text: 'Дворец стоял над рекой',
        clientRect: { left: 100, top: 100, right: 200, bottom: 120, width: 100, height: 20 },
    };

    // 1. Clicking 🟡 Цитата opens quote tag form and stays open.
    popover.openForSelection(selection);
    const yellowBtn = popover.el.querySelector('[data-pick-role="yellow"]');
    assert.ok(yellowBtn, 'expected yellow role button');
    yellowBtn.dispatchEvent(new MiniEvent('click', yellowBtn));
    assert.equal(yellowBtn.parentNode, null, 'clicked button should have been detached by innerHTML rewrite');
    assert.equal(popover.isOpen(), true, 'quote popover must remain open after clicking 🟡 Цитата');
    assert.ok(popover.el.querySelector('#qp-tag-input'), 'expected tag input form for quote');
    assert.equal(closedByOutside, 0);

    // 2. Clicking 🏷️ В тег opens tag-anchor form and stays open.
    popover.openForSelection(selection);
    const tagBtn = popover.el.querySelector('[data-pick-tag]');
    assert.ok(tagBtn, 'expected В тег button');
    tagBtn.dispatchEvent(new MiniEvent('click', tagBtn));
    assert.equal(tagBtn.parentNode, null, 'clicked В тег button should have been detached by innerHTML rewrite');
    assert.equal(popover.isOpen(), true, 'quote popover must remain open after clicking 🏷️ В тег');
    assert.ok(popover.el.querySelector('#qp-anchor-tag-input'), 'expected tag-anchor input form');
    assert.equal(closedByOutside, 0);

    // 3. Clicking 🟢 Факт/За and 🔴 Спорно also stay open.
    for (const role of ['green', 'red']) {
        popover.openForSelection(selection);
        const btn = popover.el.querySelector(`[data-pick-role="${role}"]`);
        assert.ok(btn);
        btn.dispatchEvent(new MiniEvent('click', btn));
        assert.equal(popover.isOpen(), true, `quote popover must remain open for role ${role}`);
        assert.ok(popover.el.querySelector('#qp-tag-input'));
    }
    assert.equal(closedByOutside, 0);

    // 4. Clicking outside on document still closes the popover.
    const outsideEl = doc.createElement('div');
    body.appendChild(outsideEl);
    outsideEl.dispatchEvent(new MiniEvent('click', outsideEl));
    assert.equal(closedByOutside, 1);
    assert.equal(popover.isOpen(), false);
});

test('vocabPopover stops click propagation to document', () => {
    const { doc, body } = installMiniDom();
    const container = doc.createElement('div');
    body.appendChild(container);

    let docClicks = 0;
    doc.addEventListener('click', () => docClicks++);

    const pop = createVocabPopover(container, { getProfile: () => 'deaf' });
    pop.open({ targetText: 'palace', displayText: 'Palace', sourceText: 'Дворец', gloss: { ru: 'дворец' } }, 120, 140);
    assert.equal(pop.isOpen(), true);
    pop.el.dispatchEvent(new MiniEvent('click', pop.el));
    assert.equal(docClicks, 0);
    assert.equal(pop.isOpen(), true);
});

test('quotePopover renders 📖 Значение for <= 120 chars and hides it for > 120 chars', () => {
    const { doc, body } = installMiniDom();
    const container = doc.createElement('div');
    body.appendChild(container);

    let lookupPayloads = [];
    let closedByOnClose = 0;
    const popover = createQuotePopover(container, {
        getAvailableTags: () => [],
        onSubmitQuote: async () => {},
        onUpdateQuote: async () => {},
        onDeleteQuote: async () => {},
        onSubmitTagAnchor: async () => {},
        onCopyText: () => {},
        onLookupWord: (payload) => lookupPayloads.push(payload),
        onClose: () => {
            closedByOnClose++;
        },
    });

    const shortSelection = {
        text: '«Агорафобия»',
        clientRect: { left: 100, top: 100, right: 200, bottom: 120, width: 100, height: 20 },
    };
    popover.openForSelection(shortSelection);
    const lookupBtn = popover.el.querySelector('[data-pick-lookup]');
    const copyBtn = popover.el.querySelector('[data-pick-copy]');
    assert.ok(lookupBtn, 'expected 📖 Значение button for short selection');
    assert.ok(copyBtn, 'expected 📋 Копировать button');

    lookupBtn.dispatchEvent(new MiniEvent('click', lookupBtn));
    assert.equal(lookupPayloads.length, 1);
    assert.equal(lookupPayloads[0].text, '«Агорафобия»');
    assert.equal(popover.isOpen(), false);
    assert.equal(closedByOnClose, 0);

    const longText = 'а'.repeat(121);
    popover.openForSelection({
        text: longText,
        clientRect: { left: 100, top: 100, right: 200, bottom: 120, width: 100, height: 20 },
    });
    assert.equal(popover.el.querySelector('[data-pick-lookup]'), null, 'expected 📖 Значение to be hidden for > 120 chars');
    assert.ok(popover.el.querySelector('[data-pick-copy]'), 'copy button must still be visible for long selections');
});
