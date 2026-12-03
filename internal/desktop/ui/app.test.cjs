// Isolated regression test for the actual renderer in app.html. No dependencies,
// browser profile, network, or remote filesystem. Run: node --test <this file>.
const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

class Element {
  constructor(tag) { this.tag = tag; this.children = []; this.listeners = {}; this.text = ''; }
  set textContent(value) { this.text = String(value ?? ''); this.children = []; }
  get textContent() { return this.text + this.children.map(child => child.textContent).join(''); }
  set innerHTML(_) { throw new Error('Untrusted renderer must not use innerHTML'); }
  append(...children) { this.children.push(...children); }
  replaceChildren(...children) { this.text = ''; this.children = [...children]; }
  addEventListener(event, fn) { (this.listeners[event] ||= []).push(fn); }
  click() { for (const fn of this.listeners.click || []) fn(); }
}
const html = fs.readFileSync(path.join(__dirname, 'app.html'), 'utf8');
const script = html.slice(html.indexOf('function fmtSize('), html.indexOf('function fileCd('));

test('special file names are text; every action preserves the exact path', () => {
  const names = ["single'quote", 'double"quote', 'back\\slash', '<img src=x onerror=alert(1)>', '&quot; & < >', 'line\nreturn\rseparator\u2028', "');globalThis.pwned=1;//"];
  for (const name of names) {
    for (const isDir of [true, false]) {
      const elements = { '#crumb': new Element('div'), '#fileList': new Element('div') };
      const calls = [];
      const context = vm.createContext({
        $: id => elements[id],
        document: { createElement: tag => new Element(tag), createTextNode: text => { const n = new Element('#text'); n.textContent = text; return n; } },
        fileCd: (...args) => calls.push(['cd', ...args]),
        download: (...args) => calls.push(['download', ...args]),
        renamePrompt: (...args) => calls.push(['rename', ...args]),
        delPrompt: (...args) => calls.push(['delete', ...args]),
      });
      vm.runInContext(script, context);
      const cwd = '/parent\'"\\<>&/child';
      context.renderFiles([{ name, is_dir: isDir, size: 42, mode: '<mode>', mtime: '"time"' }], cwd);
      const table = elements['#fileList'].children[0];
      assert.equal(table.tag, 'table');
      assert.equal(table.children.length, 2);
      const row = table.children[1];
      assert.equal(row.children.length, 5);
      assert.equal(row.children[0].textContent, name);
      assert.equal(row.children[0].children.length, 0);
      assert.equal(row.children[2].textContent, '<mode>');
      row.children[0].click();
      for (const button of row.children[4].children) button.click();
      const target = cwd + '/' + name;
      assert.deepEqual(calls, [[isDir ? 'cd' : 'download', target], ['download', target], ['rename', target, isDir], ['delete', target, isDir]]);
      assert.equal(context.pwned, undefined);
      calls.length = 0;
      for (const link of elements['#crumb'].children.filter(n => n.tag === 'a')) link.click();
      assert.deepEqual(calls, [['cd', '/'], ['cd', '/parent\'"\\<>&'], ['cd', cwd]]);
    }
  }
});

test('empty listing is also built as DOM text', () => {
  const elements = { '#crumb': new Element('div'), '#fileList': new Element('div') };
  const context = vm.createContext({ $: id => elements[id], document: { createElement: tag => new Element(tag), createTextNode: text => { const n = new Element('#text'); n.textContent = text; return n; } }, fileCd() {} });
  vm.runInContext(script, context);
  context.renderFiles([], '/');
  assert.equal(elements['#fileList'].children[0].textContent, '目录为空');
});
