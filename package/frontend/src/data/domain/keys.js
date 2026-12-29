// The server supplies the key IDs, localized names and applicability. Only
// the grouping and the compact date picker belong to the editor.
const groups = {
  agg: [
    ['post', '投稿', 'Post', 'postTitle', 'postId'],
    ['date', '日期', 'Date', 'publishedDate', 'archivedDate'],
    ['resource', '资源', 'Resource', 'role', 'extension'],
    ['author', '作者', 'Author', 'authorName', 'authorId'],
  ],
  data: [
    ['name', '文件名称', 'File name', 'name', 'extension'],
    ['attr', '文件属性', 'File', 'size', 'role'],
    ['image', '图片属性', 'Image', 'width', 'height'],
    ['post', '所属投稿', 'Post', 'postId', 'postTitle'],
    ['author', '所属作者', 'Author', 'authorName', 'authorId'],
    ['published', '发布时间', 'Published', 'publishedYear', 'publishedMonth', 'publishedDay', 'publishedDate'],
    ['saved', '保存时间', 'Saved', 'archivedDate', 'exportDate', 'exportTime'],
    ['index', '文件序号', 'Numbering', 'position', 'imagePosition', 'exportPosition'],
  ],
};
const formats = [
  ['Date', '年月日', 'Full date'], ['YearMonth', '年月', 'Year–month'], ['Year', '年', 'Year'],
  ['MonthDay', '月日', 'Month–day'], ['Month', '月', 'Month'], ['Day', '日', 'Day'],
];

// These tell the files of a post apart. A post itself is one file under its own title, so with them every post would
// be called the same, or nothing at all.
const ofFiles = new Set(['name', 'extension', 'role', 'size', 'width', 'height', 'position', 'imagePosition']);

/** mode: what is named with them, 'posts' or 'files' */
export function editorKeys({ keys, customAvailable, customReason }, lang, mode) {
  const label = (zh, en) => lang === 'en' ? en : zh;
  const catalog = { custom: { enabled: customAvailable, reason: customReason } };
  for (const column of ['agg', 'data']) {
    const kind = column === 'agg' ? 'aggregate' : 'data';
    const available = keys.filter((k) => (k.kind === 'both' || k.kind === kind) && (mode === 'files' || !ofFiles.has(k.id)));
    const byId = new Map(available.map((key) => [key.id, key]));
    catalog.custom[column] = available.filter((k) => k.id.startsWith('custom:'));
    catalog[column] = groups[column].map(([id, zh, en, ...ids]) => ({
      id, label: label(zh, en),
      keys: ids.map((name) => byId.get(name)).filter(Boolean).map((key) => {
        if (id !== 'date') return key;
        const prefix = key.id.slice(0, -4);
        return { ...key, formats: formats.map(([suffix, zh, en]) => ({
          id: prefix + suffix, label: label(zh, en),
        })).filter((fmt) => byId.has(fmt.id)) };
      }),
    })).filter((group) => group.keys.length);
  }
  return catalog;
}
