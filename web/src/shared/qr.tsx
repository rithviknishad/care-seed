import { encode } from "uqr";

/** A scannable QR code, drawn as one SVG path. */
export function QR({ text, label, className }: { text: string; label: string; className?: string }) {
  const { data, size } = encode(text, { border: 2, ecc: "M" });
  let d = "";
  data.forEach((row, y) => row.forEach((on, x) => on && (d += `M${x} ${y}h1v1h-1z`)));
  return (
    <svg className={className} viewBox={`0 0 ${size} ${size}`} role="img" aria-label={label} shapeRendering="crispEdges">
      <rect width={size} height={size} fill="#fff" />
      <path d={d} fill="#0a0a0a" />
    </svg>
  );
}
