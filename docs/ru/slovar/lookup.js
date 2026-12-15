'use strict';
importScripts('wasm_exec.js');

async function initialize() {
  const useGzip = typeof DecompressionStream === 'function';
  const [program, data] = await Promise.all([
    fetch(useGzip ? 'englessias.wasm.gz' : 'englessias.wasm'),
    fetch('ru-it.tsv')
  ]);
  if (!program.ok || !data.ok) throw new Error('Missing glossary files');
  let bytes = await program.arrayBuffer();
  if (new Uint8Array(bytes)[0] === 0x1f) {
    const stream = new Blob([bytes]).stream().pipeThrough(new DecompressionStream('gzip'));
    bytes = await new Response(stream).arrayBuffer();
  }
  const go = new Go();
  const {instance} = await WebAssembly.instantiate(bytes, go.importObject);
  self.glossaryText = await data.text();
  go.run(instance);
  if (typeof self.lookupTerms !== 'function') throw new Error('Missing resolver');
}

const ready = initialize();
self.onmessage = async ({data: {id, phrase}}) => {
  try {
    await ready;
    self.postMessage({id, names: JSON.parse(self.lookupTerms(phrase))});
  } catch {
    self.postMessage({id, names: null});
  }
};
