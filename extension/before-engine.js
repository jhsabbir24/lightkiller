// The engine wraps sendMessage without returning its answer, so keep the original.
globalThis.__lightkillerSend = chrome.runtime.sendMessage.bind(chrome.runtime);
