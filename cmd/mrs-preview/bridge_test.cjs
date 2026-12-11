/* Run against the built wasm, matching wasm_exec.js, and internal/mrs/testdata.
   No browser APIs beyond those provided by a dedicated worker are needed. */
const assert=require("node:assert/strict"), fs=require("node:fs"), path=require("node:path");
const [wasm,runtime,fixtureDir]=process.argv.slice(2);
if (!wasm||!runtime||!fixtureDir) throw Error("usage: node bridge_test.cjs decoder.wasm wasm_exec.js testdata");
globalThis.crypto??=require("node:crypto").webcrypto;
require(path.resolve(runtime));
(async()=>{
 const go=new Go(), {instance}=await WebAssembly.instantiate(fs.readFileSync(wasm),go.importObject);go.run(instance);
 for(const fn of ["miruMRSOpen","miruMRSPage","miruMRSExport"])assert.equal(typeof globalThis[fn],"function");
 const read=n=>new Uint8Array(fs.readFileSync(path.join(fixtureDir,n)));
 assert.ok(miruMRSPage("",0,1).error);
 assert.ok(miruMRSOpen({byteLength:4}).error);
 assert.deepEqual(miruMRSOpen(read("upstream-suffix.mrs")),{type:"domain",count:4});
 assert.deepEqual(miruMRSPage("EXAMPLE.ORG",0,10),{type:"domain",count:4,matched:1,rules:[".example.org"],offset:0,limit:10});
 assert.ok(miruMRSPage("",0,-1).error);assert.ok(miruMRSPage("",1.1,10).error);
 assert.ok(miruMRSExport(()=>false).error);assert.ok(miruMRSExport(()=>{throw Error("cancel")}).error);
 const info=miruMRSOpen(read("memory/domains-44096.mrs"));assert.equal(info.count,44096);
 const blocks=[];assert.deepEqual(miruMRSExport(chunk=>{assert.ok(chunk instanceof Uint8Array);assert.ok(chunk.length>0&&chunk.length<=65536);blocks.push(chunk);return true}),{count:44096});
 assert.ok(blocks.length>1);const text=Buffer.concat(blocks).toString();assert.equal(text.split("\n").length-1,44096);
 assert.deepEqual(miruMRSPage("",0,3).rules,text.split("\n").slice(0,3));
 assert.ok(miruMRSOpen(Uint8Array.of(77,82,83,1)).error);
 assert.ok(miruMRSPage("",0,1).error,"failed open must discard previous view");
 console.log("wasm bridge: pinned suffix, paginated search, cancellation, chunked export, invalidation PASS");process.exit(0);
})().catch(err=>{console.error(err);process.exit(1)});
