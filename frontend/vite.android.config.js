import { defineConfig } from 'vite';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);

const defaultOutDir = path.resolve(
    __dirname,
    '../android/app/build/generated/readerAssets/reader'
);

const EXTERNAL_ASSET_EXT = /\.(webp|png|jpe?g|gif|svg)$/i;

function externalizeReaderAssets() {
    const emitted = new Map();
    return {
        name: 'externalize-reader-assets',
        enforce: 'pre',
        buildStart() {
            emitted.clear();
        },
        load(id) {
            const cleanId = id.split('?')[0];
            if (!EXTERNAL_ASSET_EXT.test(cleanId) || !fs.existsSync(cleanId)) {
                return null;
            }
            const fileName = path.basename(cleanId);
            const prev = emitted.get(fileName);
            if (prev && prev !== cleanId) {
                throw new Error(`Duplicate Android reader asset name "${fileName}": ${prev} vs ${cleanId}`);
            }
            if (!prev) {
                emitted.set(fileName, cleanId);
                this.emitFile({
                    type: 'asset',
                    fileName: `img/${fileName}`,
                    source: fs.readFileSync(cleanId),
                });
            }
            return `export default ${JSON.stringify(`./img/${fileName}`)};`;
        },
    };
}

export default defineConfig({
    base: './',
    plugins: [externalizeReaderAssets()],
    build: {
        outDir: process.env.ANDROID_READER_OUT_DIR || defaultOutDir,
        emptyOutDir: true,
        assetsInlineLimit: 0,
        lib: {
            entry: path.resolve(__dirname, 'src/reader/androidEntry.js'),
            name: 'MyReaderEngineBundle',
            formats: ['iife'],
            fileName: () => 'reader-engine.js',
        },
        rollupOptions: {
            output: {
                entryFileNames: 'reader-engine.js',
                assetFileNames: 'assets/[name][extname]',
            },
        },
    },
});
