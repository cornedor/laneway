import { test, expect } from '../fixtures.mjs';

const p = text => ({ type: 'paragraph', content: [{ type: 'text', text }] });
const li = (...content) => ({ type: 'listItem', content });
const ul = (...content) => ({ type: 'bulletList', content });

test.beforeEach(async ({ page, app }) => { await page.goto(app.url); });

// open puts an editor on content in the page, the caret at the start of the paragraph at.
async function open(page, at, ...content) {
  await page.evaluate(async ([content, at]) => {
    const { rte } = await import('/js/lib/rte.js');
    const { TextSelection } = await import('/vendor/prosemirror/prosemirror-state.js');
    const r = window.editor = rte({ doc: { type: 'doc', version: 1, content }, api: {} });
    // Over the app, which keeps its own page.
    const over = document.querySelector('#editor-test') || document.body.appendChild(Object.assign(document.createElement('div'), { id: 'editor-test' }));
    over.style.cssText = 'position:fixed;inset:0;z-index:9999;background:#fff';
    over.replaceChildren(r.el);
    let pos;
    r.view.state.doc.descendants((n, q) => { if (n.isTextblock && n.textContent === at) pos = q + 1; });
    r.view.focus();
    r.view.dispatch(r.view.state.tr.setSelection(TextSelection.create(r.view.state.doc, pos)));
  }, [content, at]);
}
const shape = page => page.evaluate(() => { window.editor.view.state.doc.check(); return window.editor.view.state.doc.toString(); });

test('a list whose item starts with a nested list is shown, not kept as a chip', async ({ page }) => {
  await open(page, 'c', ul(li(ul(li(p('a')), li(p('b')))), li(p('c'))));
  await expect(page.locator('#editor-test .rte-kept')).toHaveCount(0);
  await expect(page.locator('#editor-test li')).toHaveCount(4);
  // It has no task to become: the shortcut leaves it.
  const before = await shape(page);
  await page.keyboard.press('ControlOrMeta+Shift+9');
  expect(await shape(page)).toBe(before);
});

test('a list marker typed at the start of a list item stays text', async ({ page }) => {
  for (const mark of ['- ', '1. ']) {
    await open(page, 'one', ul(li(p('one'))));
    await page.keyboard.type(mark);
    expect(await shape(page)).toBe(`doc(bulletList(listItem(paragraph("${mark}one"))))`);
  }
  await open(page, 'one', p('one'));
  await page.keyboard.type('- ');
  expect(await shape(page)).toBe('doc(bulletList(listItem(paragraph("one"))))');
});
