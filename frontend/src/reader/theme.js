import leatherTexUrl from '../assets/images/leather-texture.webp';
import parchmentTexUrl from '../assets/images/parchment-paper.webp';

export const THEME_DARK_LEATHER = {
    id: 'dark',
    sceneBg: '#211e1b',
    pageBg: '#292622',
    textColor: '#c8b473',
    headingColor: '#dec882',
    metaColor: '#7a7052',
    accent: '#9c7838',
    accentBright: '#c8a258',
    coverBg: '#1b1410',
    coverBorder: '#8c6932',
    edgeColor: '#3a342c',
    edgeLine: '#1d1915',
    spineDark: 'rgba(0,0,0,0.58)',
    spineMid: 'rgba(0,0,0,0.18)',
    vignette: 'rgba(8,6,4,0.68)',
    rulerTint: 'rgba(10,8,5,0.28)',
    rulerBand: 'rgba(200,162,88,0.09)',
    isDark: true,
    cacheKey: 'dark:#292622:#c8b473',
};

export const THEME_WARM_PARCHMENT = {
    id: 'light',
    sceneBg: '#dcd2be',
    pageBg: '#f6efe0',
    textColor: '#2b2116',
    headingColor: '#1d150c',
    metaColor: '#857560',
    accent: '#9c7838',
    accentBright: '#b98d46',
    coverBg: '#4c3422',
    coverBorder: '#a88142',
    edgeColor: '#e5dac4',
    edgeLine: '#c5b79c',
    spineDark: 'rgba(43,33,22,0.34)',
    spineMid: 'rgba(43,33,22,0.09)',
    vignette: 'rgba(60,46,30,0.28)',
    rulerTint: 'rgba(43,33,22,0.15)',
    rulerBand: 'rgba(156,120,56,0.09)',
    isDark: false,
    cacheKey: 'light:#f6efe0:#2b2116',
};

function parseArgbColor(hex, fallback = [41, 38, 34, 1]) {
    const clean = String(hex || '').trim().replace('#', '');
    if (clean.length === 3) {
        return [
            parseInt(clean[0] + clean[0], 16) || 0,
            parseInt(clean[1] + clean[1], 16) || 0,
            parseInt(clean[2] + clean[2], 16) || 0,
            1,
        ];
    }
    if (clean.length === 6) {
        return [
            parseInt(clean.slice(0, 2), 16) || 0,
            parseInt(clean.slice(2, 4), 16) || 0,
            parseInt(clean.slice(4, 6), 16) || 0,
            1,
        ];
    }
    if (clean.length === 8) {
        const a = parseInt(clean.slice(0, 2), 16);
        const r = parseInt(clean.slice(2, 4), 16);
        const g = parseInt(clean.slice(4, 6), 16);
        const b = parseInt(clean.slice(6, 8), 16);
        if (!Number.isNaN(a) && !Number.isNaN(r) && !Number.isNaN(g) && !Number.isNaN(b)) {
            return [r, g, b, Math.max(0, Math.min(1, a / 255))];
        }
    }
    return [...fallback];
}

function rgbHex([r, g, b]) {
    const clamp = (v) => Math.max(0, Math.min(255, Math.round(v)));
    return (
        '#' +
        [clamp(r), clamp(g), clamp(b)]
            .map((v) => v.toString(16).padStart(2, '0'))
            .join('')
    );
}

function rgbaCss([r, g, b, a = 1]) {
    const cr = Math.max(0, Math.min(255, Math.round(r)));
    const cg = Math.max(0, Math.min(255, Math.round(g)));
    const cb = Math.max(0, Math.min(255, Math.round(b)));
    const ca = Math.max(0, Math.min(1, a));
    if (ca >= 0.996) {
        return `rgb(${cr},${cg},${cb})`;
    }
    return `rgba(${cr},${cg},${cb},${ca.toFixed(3)})`;
}

function mixRgb(a, b, t) {
    return [
        a[0] + (b[0] - a[0]) * t,
        a[1] + (b[1] - a[1]) * t,
        a[2] + (b[2] - a[2]) * t,
        a[3] ?? 1,
    ];
}

function mixHex(hexA, hexB, t) {
    const a = parseArgbColor(hexA);
    const b = parseArgbColor(hexB);
    return rgbHex(mixRgb(a, b, t));
}

function relativeLuminance(rgb) {
    const arr = Array.isArray(rgb) ? rgb : parseArgbColor(rgb);
    const lin = [arr[0], arr[1], arr[2]].map((v) => {
        const s = v / 255;
        return s <= 0.03928 ? s / 12.92 : Math.pow((s + 0.055) / 1.055, 2.4);
    });
    return 0.2126 * lin[0] + 0.7152 * lin[1] + 0.0722 * lin[2];
}

function builtinCurlColor(bgImage, pageBgSolid, isDark) {
    switch (bgImage) {
        case 'builtin:slate': return '#252c34';
        case 'builtin:night_stone': return '#1d1f24';
        case 'builtin:leather': return '#2a1d15';
        case 'builtin:parchment': return '#efe4cd';
        case 'builtin:warm_paper': return '#f5eedc';
        default: return pageBgSolid || (isDark ? '#25262a' : '#f3ece0');
    }
}

export function resolveReaderTheme(settings = {}) {
    const bgRaw = (settings.backgroundColor || THEME_WARM_PARCHMENT.pageBg).trim();
    const fgRaw = (settings.textColor || THEME_WARM_PARCHMENT.textColor).trim();
    const bgImage = String(settings.backgroundImage || '').trim();
    const bgRgba = parseArgbColor(bgRaw, [246, 239, 224, 1]);
    const fgRgba = parseArgbColor(fgRaw, [43, 33, 22, 1]);
    const bgSolid = rgbHex(bgRgba);
    const fgSolid = rgbHex(fgRgba);
    const pageBgCss = rgbaCss(bgRgba);
    const textCss = rgbaCss(fgRgba);
    const bgLower = bgRaw.toLowerCase();
    const fgLower = fgRaw.toLowerCase();

    if (!bgImage && bgRgba[3] >= 0.996 && bgSolid === THEME_DARK_LEATHER.pageBg) {
        const isExactFg = fgRgba[3] >= 0.996 && fgSolid === THEME_DARK_LEATHER.textColor;
        return {
            ...THEME_DARK_LEATHER,
            backgroundImage: '',
            pageBgSolid: THEME_DARK_LEATHER.pageBg,
            pageBgAlpha: 1,
            curlBackColor: THEME_DARK_LEATHER.pageBg,
            textColor: textCss,
            headingColor: isExactFg ? THEME_DARK_LEATHER.headingColor : rgbaCss(mixRgb(fgRgba, [255, 255, 255, 1], 0.14)),
            metaColor: isExactFg ? THEME_DARK_LEATHER.metaColor : rgbaCss([fgRgba[0], fgRgba[1], fgRgba[2], fgRgba[3] * 0.65]),
            cacheKey: `dark:${bgLower}:${fgLower}`,
        };
    }

    if (!bgImage && bgRgba[3] >= 0.996 && bgSolid === THEME_WARM_PARCHMENT.pageBg) {
        const isExactFg = fgRgba[3] >= 0.996 && fgSolid === THEME_WARM_PARCHMENT.textColor;
        return {
            ...THEME_WARM_PARCHMENT,
            backgroundImage: '',
            pageBgSolid: THEME_WARM_PARCHMENT.pageBg,
            pageBgAlpha: 1,
            curlBackColor: THEME_WARM_PARCHMENT.pageBg,
            textColor: textCss,
            headingColor: isExactFg ? THEME_WARM_PARCHMENT.headingColor : rgbaCss(mixRgb(fgRgba, [0, 0, 0, 1], 0.14)),
            metaColor: isExactFg ? THEME_WARM_PARCHMENT.metaColor : rgbaCss([fgRgba[0], fgRgba[1], fgRgba[2], fgRgba[3] * 0.65]),
            cacheKey: `light:${bgLower}:${fgLower}`,
        };
    }

    let isDark;
    if (bgImage === 'builtin:slate' || bgImage === 'builtin:leather' || bgImage === 'builtin:night_stone') {
        isDark = bgRgba[3] > 0.65 ? relativeLuminance(bgRgba) < 0.35 : true;
    } else if (bgImage === 'builtin:parchment' || bgImage === 'builtin:warm_paper') {
        isDark = bgRgba[3] > 0.65 ? relativeLuminance(bgRgba) < 0.35 : false;
    } else if (bgImage && bgRgba[3] < 0.4) {
        isDark = relativeLuminance(fgRgba) > 0.45;
    } else {
        // When no background image is set, background alpha dims toward black
        const effectiveRgb = bgImage ? bgRgba : [bgRgba[0] * bgRgba[3], bgRgba[1] * bgRgba[3], bgRgba[2] * bgRgba[3]];
        isDark = relativeLuminance(effectiveRgb) < 0.35;
    }

    const base = isDark ? THEME_DARK_LEATHER : THEME_WARM_PARCHMENT;
    const curlBackColor = builtinCurlColor(bgImage, bgSolid, isDark);

    return {
        ...base,
        id: isDark ? 'custom-dark' : 'custom-light',
        backgroundImage: bgImage,
        sceneBg: mixHex(bgSolid, isDark ? '#0c0a08' : '#8c7d65', isDark ? 0.32 : 0.24),
        pageBg: pageBgCss,
        pageBgSolid: bgSolid,
        pageBgAlpha: bgRgba[3],
        curlBackColor,
        textColor: textCss,
        headingColor: rgbaCss(mixRgb(fgRgba, isDark ? [255, 255, 255, 1] : [0, 0, 0, 1], 0.12)),
        metaColor: rgbaCss([fgRgba[0], fgRgba[1], fgRgba[2], fgRgba[3] * 0.65]),
        edgeColor: mixHex(bgSolid, isDark ? '#ffffff' : '#000000', isDark ? 0.09 : 0.11),
        edgeLine: mixHex(bgSolid, '#000000', isDark ? 0.28 : 0.22),
        isDark,
        cacheKey: `${isDark ? 'cd' : 'cl'}:${bgLower}:${fgLower}:${bgImage}`,
    };
}

const textureState = {
    dark: { img: null, pattern: null, loading: false, grainPattern: null },
    light: { img: null, pattern: null, loading: false, grainPattern: null },
};

function createGrainPattern(ctx, isDark) {
    const key = isDark ? 'dark' : 'light';
    if (textureState[key].grainPattern) {
        return textureState[key].grainPattern;
    }
    const c = document.createElement('canvas');
    c.width = 128;
    c.height = 128;
    const gctx = c.getContext('2d');
    const imgData = gctx.createImageData(128, 128);
    const data = imgData.data;
    let seed = isDark ? 1337 : 4242;
    for (let i = 0; i < data.length; i += 4) {
        seed = (seed * 1664525 + 1013904223) >>> 0;
        const n = (seed >>> 24) & 0xff;
        const v = isDark ? (n > 140 ? 255 : 0) : (n > 130 ? 255 : 110);
        data[i] = v;
        data[i + 1] = v;
        data[i + 2] = v;
        data[i + 3] = isDark ? (n % 14) : (n % 10);
    }
    gctx.putImageData(imgData, 0, 0);
    const pat = ctx.createPattern(c, 'repeat');
    textureState[key].grainPattern = pat;
    return pat;
}

export function getSceneTexture(ctx, isDark, onReady) {
    const key = isDark ? 'dark' : 'light';
    const entry = textureState[key];

    if (!entry.pattern && !entry.loading) {
        entry.loading = true;
        const img = new Image();
        img.onload = () => {
            entry.img = img;
            entry.pattern = ctx.createPattern(img, 'repeat');
            entry.loading = false;
            if (typeof onReady === 'function') {
                onReady();
            }
        };
        img.onerror = () => {
            entry.loading = false;
        };
        img.src = isDark ? leatherTexUrl : parchmentTexUrl;
    }

    if (entry.img && !entry.pattern) {
        entry.pattern = ctx.createPattern(entry.img, 'repeat');
    }

    return {
        imagePattern: entry.pattern,
        grainPattern: createGrainPattern(ctx, isDark),
    };
}

export function drawSceneBackground(ctx, width, height, theme, onTextureReady) {
    ctx.save();
    ctx.fillStyle = theme.sceneBg;
    ctx.fillRect(0, 0, width, height);

    const { imagePattern, grainPattern } = getSceneTexture(ctx, theme.isDark, onTextureReady);
    if (imagePattern) {
        ctx.globalAlpha = theme.isDark ? 0.24 : 0.22;
        ctx.fillStyle = imagePattern;
        ctx.fillRect(0, 0, width, height);
    } else if (grainPattern) {
        ctx.globalAlpha = 0.7;
        ctx.fillStyle = grainPattern;
        ctx.fillRect(0, 0, width, height);
    }

    ctx.globalAlpha = 1;
    const cx = width * 0.5;
    const cy = height * 0.5;
    const maxR = Math.hypot(cx, cy);
    const grad = ctx.createRadialGradient(cx, cy, maxR * 0.28, cx, cy, maxR * 1.05);
    grad.addColorStop(0, 'rgba(0,0,0,0)');
    grad.addColorStop(1, theme.vignette);
    ctx.fillStyle = grad;
    ctx.fillRect(0, 0, width, height);
    ctx.restore();
}

const pageBgImages = new Map();

function getOrLoadPageImage(key, url, onReady) {
    let entry = pageBgImages.get(key);
    if (!entry) {
        entry = { img: null, loaded: false, loading: true, version: 0 };
        pageBgImages.set(key, entry);
        const img = new Image();
        img.onload = () => {
            entry.img = img;
            entry.loaded = true;
            entry.loading = false;
            entry.version += 1;
            if (typeof onReady === 'function') {
                onReady();
            }
        };
        img.onerror = () => {
            entry.loading = false;
        };
        img.src = url;
    }
    return entry;
}

function resolvePageImageUrl(bgImage) {
    if (bgImage === 'builtin:parchment') return parchmentTexUrl;
    if (bgImage === 'builtin:leather') return leatherTexUrl;
    if (bgImage.startsWith('custom:')) {
        const name = bgImage.slice('custom:'.length).trim();
        if (!name) return '';
        return `https://appassets.androidplatform.net/backgrounds/${encodeURIComponent(name)}`;
    }
    return '';
}

export function getPageBackgroundVersion(theme) {
    const bgImage = theme?.backgroundImage || '';
    if (!bgImage) return 0;
    const url = resolvePageImageUrl(bgImage);
    if (!url) return 1;
    const entry = pageBgImages.get(bgImage);
    return entry?.loaded ? entry.version : 0;
}

function drawCoverImage(ctx, img, width, height) {
    const iw = img.naturalWidth || img.width || 1;
    const ih = img.naturalHeight || img.height || 1;
    const scale = Math.max(width / iw, height / ih);
    const dw = iw * scale;
    const dh = ih * scale;
    const dx = (width - dw) * 0.5;
    const dy = (height - dh) * 0.5;
    ctx.drawImage(img, dx, dy, dw, dh);
}

function drawBuiltinProceduralBg(ctx, width, height, bgImage) {
    if (bgImage === 'builtin:slate') {
        const bgGrad = ctx.createLinearGradient(0, 0, 0, height);
        bgGrad.addColorStop(0, '#36414b');
        bgGrad.addColorStop(0.5, '#2b343c');
        bgGrad.addColorStop(1, '#232b32');
        ctx.fillStyle = bgGrad;
        ctx.fillRect(0, 0, width, height);

        const cx = width * 0.5;
        const cy = height * 0.48;
        const maxR = Math.hypot(cx, cy);
        const vig = ctx.createRadialGradient(cx, cy, maxR * 0.25, cx, cy, maxR * 0.98);
        vig.addColorStop(0, 'rgba(92,110,126,0.12)');
        vig.addColorStop(0.6, 'rgba(0,0,0,0)');
        vig.addColorStop(1, 'rgba(6,9,12,0.56)');
        ctx.fillStyle = vig;
        ctx.fillRect(0, 0, width, height);

        const grain = createGrainPattern(ctx, true);
        if (grain) {
            ctx.save();
            ctx.globalAlpha = 0.45;
            ctx.fillStyle = grain;
            ctx.fillRect(0, 0, width, height);
            ctx.restore();
        }
        return true;
    }
    if (bgImage === 'builtin:night_stone') {
        const bgGrad = ctx.createLinearGradient(0, 0, width, height);
        bgGrad.addColorStop(0, '#1e2024');
        bgGrad.addColorStop(1, '#14161a');
        ctx.fillStyle = bgGrad;
        ctx.fillRect(0, 0, width, height);
        const grain = createGrainPattern(ctx, true);
        if (grain) {
            ctx.save();
            ctx.globalAlpha = 0.55;
            ctx.fillStyle = grain;
            ctx.fillRect(0, 0, width, height);
            ctx.restore();
        }
        return true;
    }
    if (bgImage === 'builtin:warm_paper') {
        const bgGrad = ctx.createLinearGradient(0, 0, 0, height);
        bgGrad.addColorStop(0, '#f7f1e3');
        bgGrad.addColorStop(1, '#efe5cf');
        ctx.fillStyle = bgGrad;
        ctx.fillRect(0, 0, width, height);
        const grain = createGrainPattern(ctx, false);
        if (grain) {
            ctx.save();
            ctx.globalAlpha = 0.55;
            ctx.fillStyle = grain;
            ctx.fillRect(0, 0, width, height);
            ctx.restore();
        }
        return true;
    }
    return false;
}

export function drawPageBackground(ctx, width, height, theme, onReady) {
    const bgImage = theme?.backgroundImage || '';
    const alpha = theme?.pageBgAlpha ?? 1;

    if (bgImage) {
        ctx.save();
        if (!drawBuiltinProceduralBg(ctx, width, height, bgImage)) {
            const url = resolvePageImageUrl(bgImage);
            if (url) {
                const entry = getOrLoadPageImage(bgImage, url, onReady);
                if (entry.loaded && entry.img) {
                    drawCoverImage(ctx, entry.img, width, height);
                } else {
                    ctx.fillStyle = theme.curlBackColor || theme.pageBgSolid || '#25262a';
                    ctx.fillRect(0, 0, width, height);
                }
            } else {
                ctx.fillStyle = theme.pageBgSolid || '#25262a';
                ctx.fillRect(0, 0, width, height);
            }
        }
        if (alpha > 0.004) {
            ctx.fillStyle = theme.pageBg;
            ctx.fillRect(0, 0, width, height);
        }
        ctx.restore();
        return;
    }

    ctx.save();
    if (alpha < 0.996) {
        ctx.fillStyle = '#000000';
        ctx.fillRect(0, 0, width, height);
    }
    ctx.fillStyle = theme.pageBg;
    ctx.fillRect(0, 0, width, height);
    ctx.restore();
}
