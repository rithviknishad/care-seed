import { ChevronRight, Download, ShieldCheck } from "lucide-react";
import { useState, type KeyboardEvent } from "react";

import { QR } from "./qr";
import { detectOS, type OS } from "./util";

const TRUST: Record<OS, { label: string; file: "crt" | "mobileconfig"; dl: string; steps: string[] }> = {
  android: {
    label: "Android",
    file: "crt",
    dl: "Download certificate",
    steps: [
      "Tap Download certificate.",
      "Open Settings → Security → More security settings → Install a certificate → CA certificate. The names vary a little between phones.",
      "Choose the file you downloaded, and confirm.",
    ],
  },
  ios: {
    label: "iPhone",
    file: "mobileconfig",
    dl: "Download profile",
    steps: [
      "Tap Download profile, then Allow.",
      "Open Settings → Profile Downloaded → Install.",
      "Then Settings → General → About → Certificate Trust Settings, and turn on the Care certificate.",
    ],
  },
  windows: {
    label: "Windows",
    file: "crt",
    dl: "Download certificate",
    steps: [
      "Download the certificate and open it.",
      "Choose Install Certificate → Local Machine, then Trusted Root Certification Authorities.",
      "Restart your browser.",
    ],
  },
  mac: {
    label: "Mac",
    file: "crt",
    dl: "Download certificate",
    steps: [
      "Download the certificate and open it. Keychain Access opens.",
      "Double-click the Care certificate, open Trust, and choose Always Trust.",
      "Restart your browser.",
    ],
  },
  linux: {
    label: "Linux",
    file: "crt",
    dl: "Download certificate",
    steps: [
      "Download the certificate.",
      "Chrome: Settings → Privacy and security → Security → Manage certificates → Authorities → Import.",
      "Firefox: Settings → Privacy & Security → View Certificates → Authorities → Import.",
    ],
  },
};

const ORDER: OS[] = ["android", "ios", "windows", "mac", "linux"];

/** How to make a device trust this box's root certificate, for each kind of device, with a QR
 * code that opens the same steps on a phone (over plain HTTP, so it opens before trust). */
export function TrustSteps({ ip, addresses, qr = true }: { ip?: string; addresses?: string[]; qr?: boolean }) {
  const here = detectOS();
  const [os, setOS] = useState<OS>(here);
  const t = TRUST[os];
  const onKey = (e: KeyboardEvent, i: number) => {
    const map: Record<string, number> = {
      ArrowRight: (i + 1) % ORDER.length,
      ArrowLeft: (i - 1 + ORDER.length) % ORDER.length,
      Home: 0,
      End: ORDER.length - 1,
    };
    if (e.key in map) {
      e.preventDefault();
      const next = ORDER[map[e.key]];
      setOS(next);
      document.getElementById(`trust-tab-${next}`)?.focus();
    }
  };
  const phoneURL = ip ? `http://${ip}/_seed/trust` : "";
  return (
    <div className="s-body">
      <div className="seg" role="tablist" aria-label="Type of device">
        {ORDER.map((k, i) => (
          <button
            key={k}
            type="button"
            role="tab"
            id={`trust-tab-${k}`}
            aria-selected={k === os}
            aria-controls="trust-panel"
            tabIndex={k === os ? 0 : -1}
            onClick={() => setOS(k)}
            onKeyDown={(e) => onKey(e, i)}
          >
            {TRUST[k].label}
            {k === here && <span className="here">This device</span>}
          </button>
        ))}
      </div>
      <div className="trust">
        <div id="trust-panel" className="os-panel" role="tabpanel" aria-labelledby={`trust-tab-${os}`}>
          <ol className="ol-steps">
            {t.steps.map((s) => (
              <li key={s}>{s}</li>
            ))}
          </ol>
          <a className="btn btn-outline-primary" href={`/_seed/ca.${t.file}`} download>
            <Download className="ic" aria-hidden="true" />
            {t.dl}
          </a>
        </div>
        {qr && phoneURL && (
          <details className="qr-details" open={matchMedia("(min-width: 640px)").matches}>
            <summary className="disclose-sum">
              <ChevronRight className="ic chev" aria-hidden="true" />
              Setting up a phone? Show a QR code
            </summary>
            <figure className="qr-box">
              <QR text={phoneURL} label={`QR code that opens ${phoneURL} on a phone`} />
              <figcaption>
                Scan with the phone&rsquo;s camera
                <br />
                <span className="mono small">{phoneURL.replace("http://", "")}</span>
              </figcaption>
            </figure>
          </details>
        )}
      </div>
      {addresses && addresses.length > 0 && (
        <p className="note">
          <ShieldCheck className="ic" aria-hidden="true" />
          <span>
            The certificate only vouches for this box. Care will be at{" "}
            {addresses.map((a, i) => (
              <span key={a}>
                {i > 0 && (i === addresses.length - 1 ? " and " : ", ")}
                <strong>{a}</strong>
              </span>
            ))}
            .
          </span>
        </p>
      )}
    </div>
  );
}

/** The box's IP address among its addresses ("https://192.168.1.20"), if it has one. */
export function ipOf(addresses: string[] = []) {
  for (const a of addresses) {
    const h = a.replace(/^https?:\/\//, "");
    if (/^\d+\.\d+\.\d+\.\d+$/.test(h)) return h;
  }
  return "";
}
