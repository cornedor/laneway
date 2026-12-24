// Jira's content drawn and edited: github.com/cornedor/adf, whose files the server hands out under
// /adf/ (server.go), set up here with what only this app knows. Import it from here, not from /adf/.
// The editor (adf/js/rte.js) loads apart, with the first text box that shows it: mdedit.js.
import { configure } from '../../adf/js/host.js';
import { api } from './api.js';
import { bus } from './bus.js';
import { avatar } from './badge.js';
import { T } from './i18n.js';

export { render, plain, glyph, emojiTable } from '../../adf/js/md.js';
export { jiraKey } from '../../adf/js/issuepill.js';
export { htmlToMd, rich } from '../../adf/js/html2md.js';

const cards = new Map(); // key → Promise of its card, null when it can't be had
bus.on('issue:changed', ({ key } = {}) => cards.delete(key));

configure({
  T, avatar,
  issueHref: key => '/issue/' + key,
  issueCard: key => {
    if (!cards.has(key)) cards.set(key, api.get('/issues/' + encodeURIComponent(key) + '/card').catch(() => null));
    return cards.get(key);
  },
  // The server's highlighter (chroma), as the merge request diff's.
  highlight: (lang, code) => api.post('/highlight', { Lang: lang, Code: code }).then(r => r && r.Spans),
});
