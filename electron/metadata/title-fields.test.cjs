const test=require('node:test'),assert=require('node:assert/strict');
const {vndbTitleFields}=require('./title-fields.cjs');
test('provider language tags retain original and translated names without guessing the script',()=>{
 for(const original of ['雪国','Original English']){
  const result=vndbTitleFields({title:'Provider default',alttitle:'Other alias',titles:[{lang:'ja',main:true,title:original},{lang:'zh-Hans',title:'中文译名'},{lang:'en',title:'English translation'}]});
  assert.equal(result.originalTitle,original);assert.equal(result.localizedTitles.zh,'中文译名');assert.equal(result.localizedTitles.en,'English translation');assert.ok(result.titleAliases.includes(original));
 }
 assert.deepEqual(vndbTitleFields({title:'Fate/stay night',titles:[{title:'未知语言别名'}]}).localizedTitles,{});
});
