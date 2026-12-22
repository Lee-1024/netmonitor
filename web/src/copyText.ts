export async function copyText(value: string): Promise<boolean> {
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
