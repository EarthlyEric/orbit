import qrcode from "qrcode-generator";

/**
 * Renders a QR code locally as SVG; the payload never leaves the browser.
 * Dark modules on a light quiet zone keep it scannable by every reader.
 */
export function QrCode({ value, label, size = 224 }: { value: string; label: string; size?: number }) {
  const qr = qrcode(0, "M");
  qr.addData(value, "Byte");
  qr.make();
  const count = qr.getModuleCount();
  const margin = 4;
  const extent = count + margin * 2;
  let path = "";
  for (let row = 0; row < count; row++) {
    for (let col = 0; col < count; col++) {
      if (qr.isDark(row, col)) path += `M${col + margin} ${row + margin}h1v1h-1z`;
    }
  }
  return (
    <svg
      className="qr-code"
      role="img"
      aria-label={label}
      width={size}
      height={size}
      viewBox={`0 0 ${extent} ${extent}`}
      shapeRendering="crispEdges"
    >
      <rect width={extent} height={extent} className="qr-code-quiet" />
      <path d={path} className="qr-code-modules" />
    </svg>
  );
}
