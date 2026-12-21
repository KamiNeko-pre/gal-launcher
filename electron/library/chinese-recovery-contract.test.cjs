const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm'),ts=require('typescript');
test('technical exception text is not sent directly to a transient user notice',()=>{
 for(const file of ['../../src/useLibrary.ts','../../src/main.tsx']){
  const source=fs.readFileSync(require.resolve(file),'utf8'),ast=ts.createSourceFile(file,source,ts.ScriptTarget.Latest,true,file.endsWith('tsx')?ts.ScriptKind.TSX:ts.ScriptKind.TS);const violations=[];
  function visit(n){if(ts.isCallExpression(n)&&n.expression.getText(ast)==='setNotice'&&/\b(error|reason)\.(message|stack)|String\((error|reason)\)/.test(n.arguments.map(a=>a.getText(ast)).join(' ')))violations.push(ast.getLineAndCharacterOfPosition(n.pos).line+1);ts.forEachChild(n,visit);}visit(ast);
  assert.deepEqual(violations,[],`${file}: raw errors belong in details, not the main notice`);
 }
});
test('metadata queue rejection is handled, keeps local entries and offers retry',async()=>{
 const source=fs.readFileSync(require.resolve('../../src/useLibrary.ts'),'utf8'),ast=ts.createSourceFile('useLibrary.ts',source,ts.ScriptTarget.Latest,true,ts.ScriptKind.TS);let fn;
 function visit(n){if(ts.isFunctionDeclaration(n)&&n.name?.text==='enrichImportedGames')fn=n;ts.forEachChild(n,visit);}visit(ast);
 let fail=true,issue,summary;const games=[{id:'g',title:'Imported'}];const c=vm.createContext({Error,window:{galLauncher:{enqueueMetadata:async()=>{if(fail)throw Error('ECONNRESET backend failure');return {total:1,remaining:1,processed:0};}}},setBulkEnrichment:v=>summary=v,setNotice(){},reportFailure:(...args)=>issue=args});
 vm.runInContext(ts.transpileModule(fn.getText(ast),{compilerOptions:{target:ts.ScriptTarget.ES2022}}).outputText,c);
 await c.enrichImportedGames(games);assert.equal(games[0].title,'Imported');assert.equal(issue[0],'资料补全未能开始');assert.equal(typeof issue[3],'function');assert.ok(!issue[1].includes('ECONNRESET'));
 fail=false;await issue[3]();assert.equal(summary.total,1);
});
test('unexpected async failure has Chinese recovery and exports the latest snapshot callback',async()=>{
 const source=fs.readFileSync(require.resolve('../../src/useLibrary.ts'),'utf8'),ast=ts.createSourceFile('useLibrary.ts',source,ts.ScriptTarget.Latest,true,ts.ScriptKind.TS);let effect;
 function visit(n){if(ts.isCallExpression(n)&&n.expression.getText(ast)==='useEffect'&&n.arguments[0]?.getText(ast).includes('const showUnexpectedFailure'))effect=n;ts.forEachChild(n,visit);}visit(ast);assert.ok(effect);
 const listeners={},calls=[];let issue;const c=vm.createContext({games:[],bookshelves:[],libraryBlocked:null,hydratedRef:{current:true},exportCurrentBackupRef:{current:async()=>calls.push('old')},useEffect:fn=>fn(),window:{addEventListener:(name,fn)=>listeners[name]=fn,removeEventListener(){},location:{reload:()=>calls.push('reload')}},reportFailure:(...args)=>issue=args});
 vm.runInContext(ts.transpileModule(effect.getText(ast),{compilerOptions:{target:ts.ScriptTarget.ES2022}}).outputText,c);
 listeners.unhandledrejection({reason:Error('unexpected English detail')});assert.equal(issue[0],'当前操作遇到了意外问题');assert.ok(!issue[1].includes('unexpected English'));assert.equal(issue[4],'导出当前修改备份');
 c.exportCurrentBackupRef.current=async()=>calls.push('latest');await issue[3]();assert.deepEqual(calls,['latest']);
 c.hydratedRef.current=false;listeners.error({message:'English stack'});assert.equal(issue[4],'重新载入界面');
});
