// Pure-JS HSV Color Picker with 2D Saturation/Value canvas, Hue slider, and HEX input.

export function createColorPicker({ label, initialColor, onChange }) {
    const container = document.createElement('div');
    container.className = 'color-picker';

    let hsv = hexToHsv(initialColor || '#FFFFFF');

    container.innerHTML = `
        <div class="color-picker__header">
            <span class="color-picker__label">${label}</span>
            <div class="color-picker__hex-wrap">
                <span class="color-picker__swatch"></span>
                <input type="text" class="color-picker__hex" maxlength="7" value="${hsvToHex(hsv.h, hsv.s, hsv.v)}" spellcheck="false"/>
            </div>
        </div>
        <div class="color-picker__body">
            <div class="color-picker__sv-wrap">
                <canvas class="color-picker__sv" width="220" height="120"></canvas>
                <div class="color-picker__cursor"></div>
            </div>
            <input type="range" class="color-picker__hue" min="0" max="360" value="${Math.round(hsv.h)}" />
        </div>
    `;

    const svCanvas = container.querySelector('.color-picker__sv');
    const svWrap = container.querySelector('.color-picker__sv-wrap');
    const cursor = container.querySelector('.color-picker__cursor');
    const hueSlider = container.querySelector('.color-picker__hue');
    const hexInput = container.querySelector('.color-picker__hex');
    const swatch = container.querySelector('.color-picker__swatch');

    function drawSV() {
        const ctx = svCanvas.getContext('2d');
        const w = svCanvas.width;
        const h = svCanvas.height;

        ctx.fillStyle = `hsl(${hsv.h}, 100%, 50%)`;
        ctx.fillRect(0, 0, w, h);

        const whiteGrad = ctx.createLinearGradient(0, 0, w, 0);
        whiteGrad.addColorStop(0, 'rgba(255,255,255,1)');
        whiteGrad.addColorStop(1, 'rgba(255,255,255,0)');
        ctx.fillStyle = whiteGrad;
        ctx.fillRect(0, 0, w, h);

        const blackGrad = ctx.createLinearGradient(0, 0, 0, h);
        blackGrad.addColorStop(0, 'rgba(0,0,0,0)');
        blackGrad.addColorStop(1, 'rgba(0,0,0,1)');
        ctx.fillStyle = blackGrad;
        ctx.fillRect(0, 0, w, h);

        cursor.style.left = `${hsv.s * 100}%`;
        cursor.style.top = `${(1 - hsv.v) * 100}%`;
    }

    function updateUI(emit = true) {
        const hex = hsvToHex(hsv.h, hsv.s, hsv.v);
        swatch.style.backgroundColor = hex;
        if (document.activeElement !== hexInput) {
            hexInput.value = hex;
        }
        drawSV();
        if (emit && onChange) {
            onChange(hex);
        }
    }

    function handleSVPointer(e) {
        const rect = svWrap.getBoundingClientRect();
        const x = Math.max(0, Math.min(rect.width, e.clientX - rect.left));
        const y = Math.max(0, Math.min(rect.height, e.clientY - rect.top));
        hsv.s = x / rect.width;
        hsv.v = 1 - y / rect.height;
        updateUI(true);
    }

    svWrap.addEventListener('pointerdown', (e) => {
        svWrap.setPointerCapture(e.pointerId);
        handleSVPointer(e);
        const onMove = (ev) => handleSVPointer(ev);
        const onUp = () => {
            svWrap.removeEventListener('pointermove', onMove);
            svWrap.removeEventListener('pointerup', onUp);
        };
        svWrap.addEventListener('pointermove', onMove);
        svWrap.addEventListener('pointerup', onUp);
    });

    hueSlider.addEventListener('input', () => {
        hsv.h = Number(hueSlider.value);
        updateUI(true);
    });

    hexInput.addEventListener('input', () => {
        let val = hexInput.value.trim();
        if (!val.startsWith('#')) val = '#' + val;
        if (/^#[0-9a-fA-F]{6}$/.test(val)) {
            hsv = hexToHsv(val);
            hueSlider.value = String(Math.round(hsv.h));
            updateUI(true);
        }
    });

    updateUI(false);
    return container;
}

function hexToHsv(hex) {
    const clean = hex.replace('#', '');
    const r = parseInt(clean.slice(0, 2), 16) / 255 || 0;
    const g = parseInt(clean.slice(2, 4), 16) / 255 || 0;
    const b = parseInt(clean.slice(4, 6), 16) / 255 || 0;
    const max = Math.max(r, g, b);
    const min = Math.min(r, g, b);
    const d = max - min;
    let h = 0;
    if (d !== 0) {
        if (max === r) h = ((g - b) / d) % 6;
        else if (max === g) h = (b - r) / d + 2;
        else h = (r - g) / d + 4;
        h = Math.round(h * 60);
        if (h < 0) h += 360;
    }
    const s = max === 0 ? 0 : d / max;
    return { h, s, v: max };
}

function hsvToHex(h, s, v) {
    const c = v * s;
    const x = c * (1 - Math.abs(((h / 60) % 2) - 1));
    const m = v - c;
    let r = 0, g = 0, b = 0;
    if (h < 60) [r, g, b] = [c, x, 0];
    else if (h < 120) [r, g, b] = [x, c, 0];
    else if (h < 180) [r, g, b] = [0, c, x];
    else if (h < 240) [r, g, b] = [0, x, c];
    else if (h < 300) [r, g, b] = [x, 0, c];
    else [r, g, b] = [c, 0, x];

    const toHex = (n) => Math.round((n + m) * 255).toString(16).padStart(2, '0').toUpperCase();
    return `#${toHex(r)}${toHex(g)}${toHex(b)}`;
}
