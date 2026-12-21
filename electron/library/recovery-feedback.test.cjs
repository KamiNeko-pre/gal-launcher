const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm'),ts=require('typescript');
function harness(api){
 const source=fs.readFileSync(require.resolve('../../src/useLibrary.ts'),'utf8'),ast=ts.createSourceFile('useLibrary.ts',source,ts.ScriptTarget.Latest,true,ts.ScriptKind.TS),parts=[];
 function visit(n){if(ts.isFunctionDeclaration(n)&&['saveCurrentLibrary','reportFailure','runRecovery','importBackup'].includes(n.name?.text))parts.push(n.getText(ast));ts.forEachChild(n,visit);}visit(ast);
 const c=vm.createContext({Error,games:[{id:'a',title:'Changed'}],bookshelves:[],window:{galLauncher:api},saveAttemptRef:{current:0},recoveryBusy:false,saveFailure:null,operationFailure:null,
 setSaveFailure:v=>c.saveFailure=typeof v==='function'?v(c.saveFailure):v,
 setOperationFailure:v=>c.operationFailure=typeof v==='function'?v(c.operationFailure):v,
 setRecoveryBusy:v=>c.recoveryBusy=v,libraryBlocked:{kind:'bad-json'},hydratedRef:{current:false},collectionPreferences:{all:{sort:'old'}},
 setGames:v=>c.games=v,setBookshelves:v=>c.bookshelves=v,setLibraryBlocked:v=>c.libraryBlocked=v,setCollectionPreferences:v=>c.collectionPreferences=v,
 setSelectedId(){},setCollectionScope(){},setCollectionBookshelfId(){},setNotice(){}});
 vm.runInContext(ts.transpileModule(parts.join('\n'),{compilerOptions:{target:ts.ScriptTarget.ES2022}}).outputText,c);return c;
}
test('failed save stays visible with an executable retry and only clears after a successful write',async()=>{
 let fail=true,saved;const h=harness({saveLibraryDocument:async doc=>{if(fail)throw Error('ENOSPC');saved=doc;}});
 assert.equal(typeof h.saveCurrentLibrary,'function','save owner must expose a retryable operation');
 await assert.rejects(h.saveCurrentLibrary());assert.equal(h.saveFailure.title,'修改尚未保存到磁盘');assert.match(h.saveFailure.guidance,/不要关闭或重启/);assert.equal(h.saveFailure.actionLabel,'重试保存');
 h.games=[{id:'a',title:'Latest unsaved change'}];fail=false;await h.saveCurrentLibrary();assert.equal(h.saveFailure,null);assert.equal(saved.games[0].title,'Latest unsaved change');
});
test('a stale success cannot hide a newer save failure',async()=>{
 let complete;const first=new Promise(r=>complete=r);let call=0;const h=harness({saveLibraryDocument:()=>++call===1?first:Promise.reject(Error('locked'))});
 assert.equal(typeof h.saveCurrentLibrary,'function');const pending=h.saveCurrentLibrary();await assert.rejects(h.saveCurrentLibrary());complete();await pending;assert.ok(h.saveFailure);
});
test('a normal save produces no failure notice',async()=>{const h=harness({saveLibraryDocument:async()=>{}});assert.equal(typeof h.saveCurrentLibrary,'function');await h.saveCurrentLibrary();assert.equal(h.saveFailure,null);});
test('retry failure keeps its Chinese guidance and details',async()=>{const h=harness({});assert.equal(typeof h.reportFailure,'function');h.reportFailure('资料查询失败','检查网络后重试',Error('offline'),async()=>{throw Error('still offline');});await h.runRecovery(h.operationFailure);assert.equal(h.operationFailure.guidance,'检查网络后重试');assert.equal(h.operationFailure.details,'still offline');assert.equal(h.recoveryBusy,false);});
test('successful backup restore exits blocked state and adopts restored sort preferences',async()=>{
 const h=harness({importLibrary:async()=>({document:{games:[{id:'restored'}],bookshelves:[],collectionPreferences:{all:{sort:'manual'}}},missing:[]})});
 await h.importBackup();assert.equal(h.libraryBlocked,null);assert.equal(h.hydratedRef.current,true);assert.equal(h.collectionPreferences.all.sort,'manual');
});
test('cancelled or failed backup restore cannot clear blocked state',async()=>{
 const h=harness({importLibrary:async()=>null});await h.importBackup();assert.ok(h.libraryBlocked);assert.equal(h.games[0].id,'a');
 h.window.galLauncher.importLibrary=async()=>{throw Error('bad backup');};await h.importBackup();assert.ok(h.libraryBlocked);assert.equal(h.operationFailure.title,'备份恢复失败');
});
