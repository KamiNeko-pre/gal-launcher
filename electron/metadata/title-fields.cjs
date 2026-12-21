function vndbTitleFields(vn) {
  const titles = Array.isArray(vn.titles) ? vn.titles : [];
  const localizedTitles = {};
  const languages = { 'zh-Hans': 'zh', 'zh-Hant': 'zh', ja: 'ja', en: 'en' };
  for (const title of titles) {
    const language = languages[title.lang];
    if (language && typeof title.title === 'string' && title.title.trim() && !localizedTitles[language]) localizedTitles[language] = title.title.trim();
  }
  const originalTitle = titles.find(title => title.main && title.title)?.title || vn.alttitle || vn.title || '';
  const titleAliases = [...new Set([vn.title, vn.alttitle, ...titles.flatMap(title => [title.title, title.latin])].filter(value => typeof value === 'string' && value.trim()).map(value => value.trim()))];
  return { originalTitle, localizedTitles, titleAliases };
}
module.exports = { vndbTitleFields };
