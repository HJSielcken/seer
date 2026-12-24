// A text as a QR code: black on white, with the quiet edge scanners need.
import qrcode from 'qrcode-generator';

export function QrCode({ text, label, size = 220 }) {
  const qr = qrcode(0, 'M');
  qr.addData(text);
  qr.make();
  const n = qr.getModuleCount(), edge = 3, full = n + 2 * edge;
  let d = '';
  for (let y = 0; y < n; y++) for (let x = 0; x < n; x++) if (qr.isDark(y, x)) d += `M${x + edge} ${y + edge}h1v1h-1z`;
  return (
    <svg class="qr" width={size} height={size} viewBox={`0 0 ${full} ${full}`} shape-rendering="crispEdges" role="img" aria-label={label}>
      <rect width={full} height={full} fill="#fff" /><path d={d} fill="#000" />
    </svg>
  );
}
