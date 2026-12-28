import { PaginatorEngine } from './PaginatorEngine.js';
import { SpreadRenderer } from './SpreadRenderer.js';
import { DeskRenderer } from './DeskRenderer.js';
import { RibbonRenderer } from './RibbonRenderer.js';
import { MobilePageRenderer } from './MobilePageRenderer.js';
import { AndroidReaderHost, initAndroidReaderHost } from './androidHost.js';
import * as theme from './theme.js';
import * as textAnchor from '../textAnchor.js';

const MyReaderEngine = {
    version: '1.1',
    PaginatorEngine,
    SpreadRenderer,
    DeskRenderer,
    RibbonRenderer,
    MobilePageRenderer,
    AndroidReaderHost,
    initAndroidReaderHost,
    theme,
    textAnchor,
};

if (typeof window !== 'undefined') {
    window.MyReaderEngine = MyReaderEngine;
    if (document.readyState === 'loading') {
        document.addEventListener('DOMContentLoaded', () => initAndroidReaderHost());
    } else {
        initAndroidReaderHost();
    }
}

export default MyReaderEngine;
