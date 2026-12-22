export async function copyText(value: string): Promise<boolean> {
  const requestId = createRequestId();
  const extensionResult = new Promise<boolean>(resolve => {
    const timer = window.setTimeout(() => resolve(false), 800);
    const listener = (event: MessageEvent) => {
      if (event.data?.type !== 'netmonitor-copy-result' || event.data.requestId !== requestId) return;
      window.clearTimeout(timer); window.removeEventListener('message', listener); resolve(event.data.ok === true);
    };
    window.addEventListener('message', listener);
  });
  window.postMessage({type:'netmonitor-copy', requestId, text:value}, '*');
  if (await extensionResult) return true;
  if (navigator.clipboard && window.isSecureContext) {
    try {
      await navigator.clipboard.writeText(value);
      return true;
    } catch {
      // Fall through to the legacy path.
    }
  }
  const area = document.createElement('textarea');
  area.value = value;
  area.style.position = 'fixed';
  area.style.position = 'fixed';
  area.style.left = '0';
  area.style.top = '0';
  area.style.width = '1px';
  area.style.height = '1px';
  area.style.padding = '0';
  area.style.border = '0';
  area.style.outline = '0';
  area.style.boxShadow = 'none';
  area.style.background = 'transparent';
  document.body.appendChild(area);
  document.body.focus();
  area.focus({preventScroll: true});
  area.select();
  area.setSelectionRange(0, area.value.length);
  try {
    return document.execCommand('copy', false);
  } finally {
    document.body.removeChild(area);
  }
}

function createRequestId(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') return crypto.randomUUID();
  if (typeof crypto !== 'undefined' && typeof crypto.getRandomValues === 'function') {
    const bytes = new Uint8Array(16);
    crypto.getRandomValues(bytes);
    return Array.from(bytes, byte => byte.toString(16).padStart(2, '0')).join('');
  }
  return `${Date.now().toString(16)}-${Math.random().toString(16).slice(2)}`;
}
