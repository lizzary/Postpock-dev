import assert from 'node:assert/strict';
import { test } from 'node:test';
import { diffPosts } from '../src/data/domain/postDiff.js';

const p = (...children) => ({ type: 'paragraph', children: children.map((c) => (typeof c === 'string' ? { text: c } : c)) });
const image = (id, caption) => ({ type: 'image', file: { id, name: id, kind: 'image' }, caption });
const post = (blocks, rest) => ({ title: 'Title', subtitle: '', lang: 'en', blocks: blocks.map((b) => (typeof b === 'string' ? p(b) : b)), ...rest });
const diff = (before, after) => diffPosts(post(before), post(after));
const says = (line) => line && (line.text ?? line.file?.id ?? line.type);
/** "same Hello", "changed Hello → Howdy", "- gone", "+ new" */
const outline = ({ rows }) => rows.map(({ kind, before, after }) => (before && after
  ? says(before) === says(after) ? `${kind} ${says(before)}` : `${kind} ${says(before)} → ${says(after)}`
  : `${kind} ${says(before ?? after)}`));
const marked = ({ before, after, marks }) => [marks.before.map(([a, b]) => before.text.slice(a, b)), marks.after.map(([a, b]) => after.text.slice(a, b))];

test('lines are compared one by one, and of a changed one only the words that differ are marked', () => {
  const d = diff(['First line', 'The set has 12 pictures in all', image('a'), 'Last line'], ['First line', 'The set has 14 pictures in all', image('a'), 'One more', 'Last line']);
  assert.deepEqual(outline(d), ['same First line', 'changed The set has 12 pictures in all → The set has 14 pictures in all', 'same a', 'added One more', 'same Last line']);
  assert.deepEqual(marked(d.rows[1]), [['12'], ['14']]);
  assert.equal(d.title, null);
  // line breaks within a paragraph divide lines just like paragraphs do
  assert.deepEqual(outline(diff(['one\ntwo\nthree'], ['one', 'three'])), ['same one', 'removed two', 'same three']);
});

test('changes that only a space or a comma divides are marked as one', () => {
  const [row] = diff(['The quick brown fox jumps over the lazy dog'], ['The slow grey fox jumps over the lazy dog']).rows;
  assert.deepEqual(marked(row), [['quick brown'], ['slow grey']]);
  const [chinese] = diffPosts(post(['今天的更新一共有十二张图片'], { lang: 'zh' }), post(['今天的更新一共有十四张图片'], { lang: 'zh' })).rows;
  assert.equal(chinese.kind, 'changed');
  assert.ok(marked(chinese).every(([part]) => part.length < 5));
});

test('a sentence that goes is marked as such, without the space beside it', () => {
  const [row] = diff(['In the order I painted them. Please keep them to yourself.'], ['In the order I painted them.']).rows;
  assert.deepEqual(marked(row), [['Please keep them to yourself.'], []]);
  assert.deepEqual(marked(diff(['Night train sketches'], ['Night train sketches (revised)']).rows[0]), [[], ['(revised)']]);
});

test('what has hardly anything in common is not a change but one line less and another more', () => {
  assert.deepEqual(outline(diff(['Same', 'Entirely different words'], ['Same', 'Nothing alike in here'])), ['same Same', 'removed Entirely different words', 'added Nothing alike in here']);
});

test('spaces, blank lines and styles are only the layout', () => {
  const before = [p('Hello ', { text: 'there', bold: true }), '', 'The end…', p('a', 'b')];
  const d = diff(before, [p('Hello  there'), 'The end...', '', '', p('ab')]);
  assert.deepEqual(d.rows.map((r) => r.kind), ['format', 'format', 'same']);
  assert.equal(d.spacing, true);
  assert.equal(diff(['a', 'b'], ['a', 'b']).spacing, false);
  // where a text is divided into runs says nothing, and neither do blank lines before the first
  assert.deepEqual(diff([p('one ', 'two')], ['', p('one two')]), { title: null, subtitle: null, spacing: false, rows: diff([p('one ', 'two')], [p('one two')]).rows });
});

test('moved content is not taken for lost', () => {
  const d = diff([image('a'), 'A sentence that is long enough', 'Middle', image('b'), 'x'], ['Middle', image('b'), 'x', 'A sentence that is long enough', image('a')]);
  assert.deepEqual(outline(d), ['away a', 'away A sentence that is long enough', 'same Middle', 'same b', 'same x', 'here A sentence that is long enough', 'here a']);
  assert.ok(!outline(d).some((row) => /removed|added/.test(row)));
});

test('a file in place of another is a change, one that is missing is a loss', () => {
  assert.deepEqual(outline(diff(['Text', image('a'), 'End'], ['Text', image('b'), 'End'])), ['same Text', 'changed a → b', 'same End']);
  assert.deepEqual(outline(diff([image('a'), 'Text', image('b')], [image('a'), 'Text'])), ['same a', 'same Text', 'removed b']);
  const video = { type: 'video', file: { id: 'v', name: 'v' } };
  assert.deepEqual(outline(diff([image('a')], [video])), ['removed a', 'added v']);
  // the caption is a line of its own
  assert.deepEqual(outline(diff([image('a', 'Draft')], [image('a', 'Final')])), ['same a', 'removed Draft', 'added Final']);
  // … unless that is only its name again, as platforms like to have it
  const file = (name) => ({ type: 'file', file: { id: 'f', name }, title: name });
  const { rows } = diff([file('v1')], [file('v2')]);
  assert.ok(rows.length === 1 && rows[0].kind === 'changed' && rows[0].renamed);
});

test('a link that leads elsewhere is a change though the text is the same', () => {
  const link = (href) => p('See ', { text: 'the shop', href });
  const [row] = diff([link('https://a.test/1')], [link('https://a.test/2')]).rows;
  assert.ok(row.kind === 'changed' && row.relinked);
  const card = (title, href = 'https://a.test') => ({ type: 'linkCard', href, title, description: '' });
  assert.deepEqual(diff([card('Old name')], [card('Another')]).rows.map((r) => r.kind), ['changed']);
  assert.deepEqual(diff([card('Name')], [card('Name', 'https://b.test')]).rows.map((r) => r.kind), ['changed']);
});

test('lists, quotes, headings and code keep what they are', () => {
  const list = (...items) => ({ type: 'list', ordered: true, start: 1, items: items.map((i) => [p(i)]) });
  const d = diff([{ type: 'heading', level: 2, children: [{ text: 'Head' }] }, list('one', 'two', 'three'), { type: 'quote', blocks: [p('said')] }, { type: 'code', text: 'a();\nb();' }],
    [{ type: 'heading', level: 3, children: [{ text: 'Head' }] }, list('one', 'three'), { type: 'quote', blocks: [p('said')] }, { type: 'code', text: 'a();\nc();' }]);
  assert.deepEqual(outline(d).slice(0, 5), ['format Head', 'same one', 'removed two', 'same three', 'same said']);
  const three = d.rows[3];
  assert.deepEqual([three.before.marker, three.after.marker, three.after.indent], ['3.', '2.', 1]);
  assert.ok(d.rows[4].after.quote === 1 && d.rows[5].after.code);
});

test('title and summary say what differs in them', () => {
  const d = diffPosts(post(['a'], { title: 'Sketches, part 1', subtitle: 'Old' }), post(['a'], { title: 'Sketches, part 2', subtitle: '' }));
  assert.deepEqual(d.title, { before: [[15, 16]], after: [[15, 16]] });
  assert.deepEqual(d.subtitle, { before: [[0, 3]], after: [] });
});

// Whatever comes out, no line may be lost on the way, and none may be shown out of its order.
function check(before, after) {
  const plain = diffPosts(post(before), post(after));
  const side = (name) => plain.rows.map((r) => r[name]).filter(Boolean).map(says);
  const lines = (blocks) => blocks.map((b) => (typeof b === 'string' ? b : b.file.id)).filter((l) => l.trim());
  assert.deepEqual(side('before'), lines(before));
  assert.deepEqual(side('after'), lines(after));
  for (const row of plain.rows) {
    assert.equal(!!row.before, !['added', 'here'].includes(row.kind));
    assert.equal(!!row.after, !['removed', 'away'].includes(row.kind));
  }
  return plain;
}

test('every line is there exactly once on its side, in its order', () => {
  let seed = 7;
  const random = (n) => { seed = (seed * 1103515245 + 12345) % 2147483648; return Math.floor((seed / 2147483648) * n); };
  const words = ['red', 'night', 'sea', 'of', 'the', 'light', 'paper', 'moon', '画', '海边的夜'];
  const some = () => (random(6) === 0 ? image('f' + random(8)) : random(7) === 0 ? '' : Array.from({ length: 1 + random(6) }, () => words[random(words.length)]).join(' '));
  for (let round = 0; round < 300; round++) {
    const before = Array.from({ length: random(14) }, some);
    const after = before.flatMap((b) => [[b], [], [some()], [b, some()], [b]][random(5)]);
    if (random(4) === 0) after.reverse();
    check(before, after);
  }
});

test('posts of many thousands of lines take moments', () => {
  const before = Array.from({ length: 20_000 }, (_, i) => `Line ${i} of a very long post`);
  const after = before.flatMap((line, i) => (i % 400 === 7 ? [] : i % 500 === 9 ? [line + ', revised'] : i % 700 === 3 ? [line, 'New ' + i] : [line]));
  const started = performance.now();
  const { rows } = check(before, after);
  assert.equal(rows.filter((r) => r.kind === 'removed').length, 50);
  assert.equal(rows.filter((r) => r.kind === 'changed').length, 40);
  // and when everything is new there is nothing to look for
  check(before, before.map((line) => 'Anew ' + line.slice(5)));
  assert.ok(performance.now() - started < 4000, `took ${performance.now() - started} ms`);
});
