import test from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import ts from 'typescript';

function harness(ids,disabled=false,itemAttribute='data-game-id') {
 const text=readFileSync(new URL('./useManualReorder.ts',import.meta.url),'utf8');
 const js=ts.transpileModule(text,{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2022}}).outputText;
 const module={exports:{}};
 const react={useCallback:f=>f,useEffect(){},useState:()=>[null,()=>{}]};
 const payloadModule={exports:{}};
 const payload=ts.transpileModule(readFileSync(new URL('./drag-payload.ts',import.meta.url),'utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS}}).outputText;
 new Function('exports',payload)(payloadModule.exports);
 new Function('exports','module','require',js)(module.exports,module,id=>id==='react'?react:payloadModule.exports);
 let saved=null;
 const hook=module.exports.useManualReorder({games:ids.map(id=>({id})),sort:'manual',disabled,itemAttribute,reorder:order=>saved=order});
 const drop=(source,target)=>hook.cardProps(target).onDrop?.({preventDefault(){},dataTransfer:{types:[payloadModule.exports.COLLECTION_REORDER_TYPE],getData:()=>source}});
 return {drop,result:()=>saved};
}
test('adjacent and distant drops move to the target slot in either direction',()=>{
 for(const [source,target,expected] of [
  ['a','b',['b','a','c','d']],['b','a',['b','a','c','d']],
  ['a','d',['b','c','d','a']],['d','b',['a','d','b','c']]
 ]){const h=harness(['a','b','c','d']);h.drop(source,target);assert.deepEqual(h.result(),expected);}
});
test('internal image reorder and external file import have separate drag ownership',()=>{
 const module={exports:{}};
 const js=ts.transpileModule(readFileSync(new URL('./drag-payload.ts',import.meta.url),'utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS}}).outputText;
 new Function('exports',js)(module.exports);
 const {isExternalFileDrag,COLLECTION_REORDER_TYPE}=module.exports;
 assert.equal(isExternalFileDrag({types:['Files','text/uri-list',COLLECTION_REORDER_TYPE]}),false);
 assert.equal(isExternalFileDrag({types:['Files',COLLECTION_REORDER_TYPE]}),false);
 assert.equal(isExternalFileDrag({types:[COLLECTION_REORDER_TYPE]}),false);
 assert.equal(isExternalFileDrag({types:['Files']}),true);
 assert.equal(isExternalFileDrag({types:['text/uri-list']}),false);
});
test('folder drops use the same forward slot semantics',()=>{
 const h=harness(['s1','s2','s3'],false,'data-shelf-id');h.drop('s1','s2');assert.deepEqual(h.result(),['s2','s1','s3']);
});
test('same slot, unknown source and disabled selection do not reorder',()=>{
 for(const [source,target,disabled] of [['a','a',false],['outside','b',false],['a','b',true]]){
  const h=harness(['a','b'],disabled);h.drop(source,target);assert.equal(h.result(),null);
 }
});

test('home projects the shared collection order while keeping its browse subset',()=>{
 const source=readFileSync(new URL('../useLibrary.ts',import.meta.url),'utf8');
 const ast=ts.createSourceFile('useLibrary.ts',source,ts.ScriptTarget.Latest,true);
 let declaration;
 function visit(node){if(ts.isVariableDeclaration(node)&&node.name.getText(ast)==='filteredGames')declaration=node;ts.forEachChild(node,visit);}
 visit(ast);assert.ok(declaration);
 const js=ts.transpileModule('const '+declaration.getText(ast)+';', {compilerOptions:{target:ts.ScriptTarget.ES2022}}).outputText;
 const sorted=Object.freeze([{id:'b'},{id:'c'},{id:'a'}]);
 for(const [subset,expected] of [[null,['b','c','a']],[['a','b'],['b','a']],[[],[]]]){
  const result=new Function('useMemo','collectionGames','collectionBrowseIds',js+'return filteredGames;')(f=>f(),sorted,subset);
  assert.deepEqual(result.map(g=>g.id),expected);assert.deepEqual(sorted.map(g=>g.id),['b','c','a']);
 }
});
