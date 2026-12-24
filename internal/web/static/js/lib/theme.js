// Themes: the kit's (kit.js), with the fonts. boot.js applies them before the first paint.
import './kit.js';
import { theme } from '../../kit/js/theme.js';
import { changed } from './metrics.js';
import fonts from './fonts.js'; // applies --font-ui / --font-mono at load

theme.start();
theme.fonts = fonts;
fonts.on(() => changed('font'));

export { theme };
export default theme;
