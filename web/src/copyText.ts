export async function copyText(value: string): Promise<boolean> {
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(value);
      return true;
    }
  } catch { /* fall through to the legacy path */ }
  const area = document.createElement('textarea');
  area.value = value;
  area.setAttribute('readonly', '');
  area.style.position = 'fixed';
  area.style.position = 'fixed';
  area.style.left = '8px';
  area.style.top = '8px';
  area.style.width = '90%';
  area.style.height = '80px';
  area.style.zIndex = '9999';
  document.body.appendChild(area);
  area.select();
  area.setSelectionRange(0, area.value.length);
  // execCommand may return true while the host browser refuses to update the
  // OS clipboard. Keep the selection visible so the user can press Ctrl+C.
  return false;
}
