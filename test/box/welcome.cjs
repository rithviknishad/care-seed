// Walks a fresh test box through Hello and the Setup Assistant as a newcomer would, then signs in
// as one of the new staff members. Needs Playwright (not a dependency of this repository):
//
//   npm install --prefix /tmp/pw playwright@1.65.2 && npx --prefix /tmp/pw playwright install chromium
//   NODE_PATH=/tmp/pw/node_modules node test/box/welcome.cjs [https://localhost:8443] [shots-dir]
//
// TEMPLATE=pharmacy walks the pharmacy solution. REPORTS=off answers "Don't send" on H7. PHONE=1 uses a
// phone-sized touch screen. H0 (the clock) and H2 (the data disk, which erases the box's first USB disk
// and restarts the box) are walked when the box shows them. READY_MIN (default 15) bounds the wait for
// Care after H8, RESTART_MIN (default 15) the restart after H2. SSH_KEY gives H6 an SSH public key for
// the box account (boxes made from an image).
const { chromium } = require("playwright");
const fs = require("node:fs");

const base = process.argv[2] || "https://localhost:8443";
const shots = process.argv[3] || "";
const template = process.env.TEMPLATE || "clinic";
const reportsOff = process.env.REPORTS === "off";
const label = template === "pharmacy" ? "Pharmacy" : "Clinic";
const facility = `Sunrise ${label}`;
// How long Care may take to get ready after H8 (the first migrate; slow under emulation): READY_MIN.
const ready = Number(process.env.READY_MIN || 15) * 60_000;

let n = 0;
let current; // the page in use, for a screenshot if the walk fails
async function shot(page, name) {
  if (!shots) return;
  fs.mkdirSync(shots, { recursive: true });
  await page.screenshot({ path: `${shots}/${String(++n).padStart(2, "0")}-${name}.png`, fullPage: true });
}

function step(msg) {
  console.log(`${new Date().toISOString().slice(11, 19)}  ${msg}`);
}

async function main() {
  const browser = await chromium.launch();
  const device = process.env.PHONE
    ? { viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true }
    : { viewport: { width: 1280, height: 900 } };
  const ctx = await browser.newContext({ ignoreHTTPSErrors: true, ...device });
  const page = (current = await ctx.newPage());
  const problems = [];
  page.on("pageerror", (e) => problems.push(`page error: ${e.message}`));
  page.on("console", (m) => m.type() === "error" && problems.push(`console: ${m.text()}`));
  const cont = (name = "Continue") => page.getByRole("button", { name, exact: true }).click();

  step("Care's front door sends a new box to Hello");
  await page.goto(base + "/");
  await page.waitForURL("**/_seed/hello/");
  const h1 = page.getByRole("heading", { name: "Choose your language" });
  const h0 = page.getByRole("heading", { name: /^Is it / });
  await Promise.race([h1.waitFor(), h0.waitFor()]);
  if (await h0.isVisible()) {
    step("H0: the box's clock is wrong; use this computer's time");
    await shot(page, "h0-clock");
    await cont("Yes, use this time");
    // The box makes new certificates for the new time, and Hello reloads.
    await h1.waitFor({ timeout: 120_000 });
  }
  await shot(page, "h1-language");
  await page.getByText("English", { exact: true }).click();
  await cont();

  // Boards whose boot disk stays read-only ask for Care's data disk (H2), and restart with it.
  const h2 = page.getByRole("heading", { name: "Where should Care keep its data?" });
  const h3 = page.getByRole("heading", { name: "What is this box for?" });
  await Promise.race([h2.waitFor(), h3.waitFor()]);
  if (await h2.isVisible()) {
    step("H2: the data disk (erase, then the box restarts)");
    await page.locator("label.choice").first().waitFor();
    await shot(page, "h2-disk");
    await cont("Erase and continue");
    await page.getByText("Tick the box to confirm").waitFor();
    await page.getByRole("checkbox").check();
    await cont("Erase and continue");
    await page.getByRole("heading", { name: /^(Preparing|Restarting)/ }).waitFor();
    await shot(page, "h2-preparing");
    await page.getByRole("heading", { name: "Restarting the box…" }).waitFor({ timeout: 300_000 });
    await shot(page, "h2-restarting");
    await h3.waitFor({ timeout: Number(process.env.RESTART_MIN || 15) * 60_000 });
    step("H2: the box is back, with its data disk");
  }

  step("H3: what this box is for");
  await h3.waitFor();
  await page.locator(`label.choice:has(.choice-title:text-is("${label}"))`).click();
  await shot(page, "h3-solution");
  await cont();

  step("H4: the name");
  await page.getByLabel(`Name of your ${label.toLowerCase()}`).fill(facility);
  await cont();

  step("H5: place and phone");
  await page.getByRole("heading", { name: /Where is it/ }).waitFor();
  await page.getByLabel("State").selectOption("Kerala");
  await page.getByLabel("District").fill("Ernakulam");
  await page.getByLabel("Pincode").fill("682001");
  await page.getByLabel("Phone number, after +91").fill("9000001234");
  await shot(page, "h5-place");
  await cont();

  step("H6: the account (a weak password first)");
  await page.getByRole("heading", { name: "Create your account" }).waitFor();
  await page.getByLabel("First name").fill("Asha");
  await page.getByLabel("Last name").fill("Varma");
  await page.getByLabel("Phone number, after +91").fill("9000000001");
  await page.getByLabel("Female").check();
  await page.getByLabel("Password", { exact: true }).fill("password123");
  await cont("Create account");
  await page.getByText("This password is too common").waitFor();
  await shot(page, "h6-common-password");
  await page.getByLabel("Password", { exact: true }).fill("lotus-kite-42");
  if (process.env.SSH_KEY) {
    // A box made from an image: the box account "care" also gets this key.
    await page.getByText("More options").click();
    await page.getByLabel(/SSH public key/).fill(process.env.SSH_KEY);
    await shot(page, "h6-ssh-key");
  }
  await cont("Create account");

  step("H7: error reports");
  await page.getByRole("heading", { name: "Send error reports?" }).waitFor();
  if (reportsOff) await page.getByText("Don’t send", { exact: true }).click();
  await shot(page, "h7-reports");
  await cont();

  step("H8: trust");
  await page.getByRole("heading", { name: "Make your devices trust this box" }).waitFor();
  await shot(page, "h8-trust");
  const crt = await page.request.get(base + "/_seed/ca.crt");
  if (crt.status() !== 200) throw new Error(`/_seed/ca.crt answered ${crt.status()}`);
  await cont();

  step("H9/H10: Care gets ready, then Hello signs Asha in");
  const h9 = page.getByRole("heading", { name: "Getting Care ready…" });
  if (await h9.isVisible().catch(() => false)) {
    await page.waitForTimeout(1500);
    await shot(page, "h9-getting-ready");
  }
  // If the setup fails, H9 says why (with the script's details): stop there, with that.
  const failed = page.locator(".alert[role=alert]");
  await Promise.race([
    page.waitForURL("**/admin/seed/welcome", { timeout: ready }),
    failed.waitFor({ timeout: ready }).then(async () => {
      const why = await failed.locator(".alert-t, .alert-d, pre").allTextContents();
      throw new Error(`Hello could not set up ${facility}:\n  ${why.join("\n  ")}`);
    }),
  ]);
  await page.getByRole("heading", { name: "Welcome to Care, Asha." }).waitFor({ timeout: 60_000 });
  await shot(page, "w1-welcome");
  const env = await (await page.request.get(base + "/runtime-env.js")).text();
  if (!env.includes("care_seed_fe")) throw new Error("runtime-env.js does not load the plug");
  if (reportsOff !== env.includes("sentry.invalid")) throw new Error(`error reports: runtime-env.js is wrong:\n${env}`);
  await cont();

  step("W2: the team");
  await page.getByRole("heading", { name: "Who works with you?" }).waitFor();
  const people =
    template === "pharmacy"
      ? [
          ["Fathima", "Rahman", "Pharmacist", "9000000021"],
          ["Arjun", "Das", "Cashier", "9000000013"],
        ]
      : [
          ["Ravi", "Menon", "Doctor", "9000000011"],
          ["Meera", "Joseph", "Nurse", "9000000012"],
        ];
  for (let i = 0; i < people.length; i++) {
    if (i > 0) await page.getByRole("button", { name: "Add person" }).click();
    const row = page.locator("fieldset.person").nth(i);
    const [first, last, role, phone] = people[i];
    await row.getByLabel("First name").fill(first);
    await row.getByLabel("Last name").fill(last);
    await row.getByLabel("Role").selectOption({ label: role });
    await row.getByLabel("Phone number, after +91").fill(phone);
  }
  await shot(page, "w2-team");
  await cont("Create sign-ins");

  step("W3: sign-in cards");
  await page.getByRole("heading", { name: "Give these to your team" }).waitFor({ timeout: 60_000 });
  await shot(page, "w3-cards");
  const cards = await page.locator("article.staff-card").evaluateAll((els) =>
    els.map((el) => {
      const dd = el.querySelectorAll("dd");
      return { name: el.querySelector(".sc-name").textContent, username: dd[0].textContent, password: dd[1].textContent };
    }),
  );
  if (cards.length !== people.length) throw new Error(`expected ${people.length} cards, found ${cards.length}`);
  console.log("           cards:", cards.map((c) => `${c.name} (${c.username})`).join(", "));
  await cont("Done");

  step("W4: ready");
  await page.getByRole("heading", { name: `${facility} is ready.` }).waitFor();
  await page.waitForTimeout(800);
  await shot(page, "w4-ready");
  await page.getByRole("button", { name: template === "pharmacy" ? "Open the pharmacy" : "Open the clinic" }).click();
  await page.waitForURL("**/facility/*/overview");
  await page.waitForLoadState("networkidle");
  await shot(page, "care-facility");

  step("This box (admin page)");
  await page.goto(base + "/admin/seed");
  await page.getByRole("heading", { name: "This box", exact: true }).waitFor({ timeout: 60_000 });
  await shot(page, "box-page");

  step("Hello is closed now");
  const fresh = await browser.newContext({ ignoreHTTPSErrors: true });
  const other = (current = await fresh.newPage());
  await other.goto(base + "/");
  await other.waitForURL("**/login");
  const st = await (await other.request.get(base + "/_seed/setup/state")).json();
  if (st.state !== "done") throw new Error(`setup state is ${st.state}`);

  step(`A staff member signs in with their card: ${cards[0].username}`);
  await other.locator("#username").fill(cards[0].username);
  await other.locator("#password").fill(cards[0].password);
  await other.locator('button[type="submit"]').first().click();
  await other.waitForURL((u) => !u.pathname.startsWith("/login"), { timeout: 60_000 });
  await other.waitForLoadState("networkidle");
  await other.getByText(facility).first().waitFor({ timeout: 60_000 });
  await shot(other, "staff-signed-in");

  await browser.close();
  // Expected: Care's service worker refuses an untrusted certificate, and H6 refused "password123" (422).
  const real = problems.filter((p) => !/service ?worker|SSL certificate|sentry|status of 422/i.test(p));
  if (real.length) console.log("Browser errors:\n  " + real.join("\n  "));
  step("PASS");
}

main().catch(async (e) => {
  console.error(e);
  if (current) await shot(current, "failed").catch(() => {});
  process.exit(1);
});
