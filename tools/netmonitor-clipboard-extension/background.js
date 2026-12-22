const offscreenUrl = 'offscreen.html';
async function ensureOffscreen() {
  const contexts = await chrome.runtime.getContexts({contextTypes: ['OFFSCREEN_DOCUMENT'], documentUrls: [chrome.runtime.getURL(offscreenUrl)]});
  if (!contexts.length) await chrome.offscreen.createDocument({url: offscreenUrl, reasons: ['CLIPBOARD'], justification: 'Copy Netmonitor event details'});
}
chrome.runtime.onMessage.addListener((message, sender) => {
  if (message.type !== 'copy') return;
  ensureOffscreen().then(() => chrome.runtime.sendMessage(message)).catch(() => chrome.tabs.sendMessage(sender.tab.id, {type: 'copy-result', requestId: message.requestId, ok: false}));
});
