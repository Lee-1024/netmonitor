window.addEventListener('message', event => {
  if (event.source !== window || event.data?.type !== 'netmonitor-copy') return;
  chrome.runtime.sendMessage({type: 'copy', requestId: event.data.requestId, text: String(event.data.text ?? '')});
});
chrome.runtime.onMessage.addListener(message => {
  if (message.type === 'copy-result') window.postMessage({type: 'netmonitor-copy-result', requestId: message.requestId, ok: message.ok}, '*');
});
