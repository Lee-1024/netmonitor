chrome.runtime.onMessage.addListener(async message => {
  if (message.type !== 'copy') return;
  let ok = false;
  try { await navigator.clipboard.writeText(message.text); ok = true; } catch {}
  const tabs = await chrome.tabs.query({url: 'http://10.54.56.88:8033/*'});
  for (const tab of tabs) if (tab.id) chrome.tabs.sendMessage(tab.id, {type: 'copy-result', requestId: message.requestId, ok});
});
