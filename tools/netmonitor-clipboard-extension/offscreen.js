chrome.runtime.onMessage.addListener(async message => {
  if (message.type !== 'copy') return;
  let ok = false;
  try {
    const area = document.createElement('textarea');
    area.value = message.text;
    area.style.position = 'fixed';
    area.style.left = '0';
    area.style.top = '0';
    area.style.width = '1px';
    area.style.height = '1px';
    document.body.appendChild(area);
    area.focus();
    area.select();
    area.setSelectionRange(0, area.value.length);
    ok = document.execCommand('copy', false);
    area.remove();
  } catch {}
  const tabs = await chrome.tabs.query({url: 'http://10.54.56.88:8033/*'});
  for (const tab of tabs) if (tab.id) chrome.tabs.sendMessage(tab.id, {type: 'copy-result', requestId: message.requestId, ok});
});
