import test from 'node:test';
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';

registerHooks({
    load(url, context, nextLoad) {
        if (/\.(jpg|jpeg|png|webp|svg|ttf|otf|woff2?)$/i.test(url)) {
            return { format: 'module', shortCircuit: true, source: 'export default "mock-asset";' };
        }
        return nextLoad(url, context);
    },
});

if (typeof globalThis.Image === 'undefined') {
    globalThis.Image = class MockImage {
        constructor() {
            this.complete = false;
            this.naturalWidth = 0;
        }
    };
}

const { SpreadRenderer } = await import('./SpreadRenderer.js');
const { DeskRenderer } = await import('./DeskRenderer.js');

function createMockCtx() {
    const grad = { addColorStop() {} };
    return {
        save() {},
        restore() {},
        setTransform() {},
        translate() {},
        rotate() {},
        scale() {},
        beginPath() {},
        moveTo() {},
        lineTo() {},
        quadraticCurveTo() {},
        arc() {},
        closePath() {},
        fill() {},
        stroke() {},
        fillRect() {},
        strokeRect() {},
        drawImage() {},
        createLinearGradient() {
            return grad;
        },
        createRadialGradient() {
            return grad;
        },
        createPattern() {
            return {};
        },
        createImageData(w, h) {
            return { data: new Uint8ClampedArray(w * h * 4) };
        },
        putImageData() {},
        fillStyle: '',
        strokeStyle: '',
        lineWidth: 1,
        shadowColor: '',
        shadowBlur: 0,
        shadowOffsetX: 0,
        shadowOffsetY: 0,
        lineCap: 'butt',
        lineJoin: 'miter',
    };
}

function createMockCanvas() {
    const ctx = createMockCtx();
    return {
        style: {},
        getContext() {
            return ctx;
        },
        getBoundingClientRect() {
            return { left: 0, top: 0, width: 1200, height: 800 };
        },
    };
}

function createMockPaginator(totalPages = 10) {
    return {
        getPageCount() {
            return totalPages;
        },
        getPageCanvas() {
            return null;
        },
        getPageHitRects() {
            return [];
        },
    };
}

if (typeof globalThis.document === 'undefined') {
    globalThis.document = {
        createElement(tag) {
            if (tag === 'canvas') {
                return createMockCanvas();
            }
            return {};
        },
    };
}

const MOCK_THEME = {
    isDark: false,
    pageBg: '#fbf8f1',
    textColor: '#24211e',
    bgImage: 'none',
    coverOuter: '#3a2215',
    coverInner: '#24140c',
    edgeColor: '#e8dec8',
    edgeLine: 'rgba(0,0,0,0.12)',
    spineMid: 'rgba(0,0,0,0.12)',
    spineDark: 'rgba(0,0,0,0.28)',
};

test('SpreadRenderer: rapid nextPage/prevPage completes active flip and starts next without dropping input', () => {
    const renderer = new SpreadRenderer();
    const pageChanges = [];
    renderer.mount(createMockCanvas(), createMockPaginator(12), MOCK_THEME, {
        onPageChange: (p) => pageChanges.push(p),
    });
    renderer.onResize(1200, 800, 1);

    assert.equal(renderer.spreadIdx, 0);

    // First flip starts
    renderer.nextPage();
    assert.equal(renderer.flip.active, true);
    assert.equal(renderer.flip.toSpread, 1);

    // Rapid second press before first finishes: commits spread 1 immediately and starts flip to spread 2
    renderer.nextPage();
    assert.equal(renderer.spreadIdx, 1);
    assert.equal(renderer.flip.active, true);
    assert.equal(renderer.flip.toSpread, 2);
    assert.deepEqual(pageChanges, [2]);

    // Rapid prevPage commits spread 2 and flips back to spread 1
    renderer.prevPage();
    assert.equal(renderer.spreadIdx, 2);
    assert.equal(renderer.flip.active, true);
    assert.equal(renderer.flip.toSpread, 1);
    assert.deepEqual(pageChanges, [2, 4]);

    renderer.destroy();
});

test('SpreadRenderer & DeskRenderer: animated flip/flight completes uniformly within ~225ms', () => {
    const spread = new SpreadRenderer();
    spread.mount(createMockCanvas(), createMockPaginator(10), MOCK_THEME, {});
    spread.onResize(1200, 800, 1);
    spread.nextPage();

    // 14 frames at ~16.6ms = ~233ms should complete the flip
    for (let i = 0; i < 14; i++) {
        spread.render(0.0167);
    }
    assert.equal(spread.flip.active, false);
    assert.equal(spread.spreadIdx, 1);
    spread.destroy();

    const desk = new DeskRenderer();
    desk.mount(createMockCanvas(), createMockPaginator(10), MOCK_THEME, {});
    desk.onResize(1200, 800, 1);
    desk.nextPage();

    for (let i = 0; i < 14; i++) {
        desk.render(0.0167);
    }
    assert.equal(desk.flight.active, false);
    assert.equal(desk.pageIdx, 1);
    desk.destroy();
});
