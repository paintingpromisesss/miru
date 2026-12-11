/* One browser-side snapshot per worker. No network calls for pages or export. */
'use strict';

let startup;
function start() {
  if (startup) return startup;
  startup = (async () => {
    importScripts('wasm_exec.js');
    const go = new Go();
    const response = await fetch('decoder.wasm', {credentials:'same-origin'});
    if (!response.ok) throw new Error('Could not load the MRS decoder');
    const { instance } = typeof WebAssembly.instantiateStreaming === 'function'
      ? await WebAssembly.instantiateStreaming(response, go.importObject)
      : await WebAssembly.instantiate(await response.arrayBuffer(), go.importObject);
    go.run(instance).catch(err => self.postMessage({fatal:err.message}));
    if (typeof self.miruMRSOpen !== 'function') throw new Error('MRS decoder did not initialize');
  })();
  return startup;
}

self.onmessage = async ({data}) => {
  const {id, action} = data;
  try {
    await start();
    let result;
    switch (action) {
    case 'open':
      result = self.miruMRSOpen(new Uint8Array(data.bytes));
      break;
    case 'page':
      result = self.miruMRSPage(data.search, data.offset, data.limit);
      break;
    case 'export':
      result = self.miruMRSExport(bytes => {
        // The Go adapter hands over a disposable typed array.
        self.postMessage({id, chunk:bytes}, [bytes.buffer]);
        return true;
      });
      break;
    default:
      throw new Error('Unknown MRS worker request');
    }
    if (result?.error) throw new Error(result.error);
    self.postMessage({id, result});
  } catch (error) {
    self.postMessage({id,error:error?.message || 'MRS worker failed'});
  }
};
