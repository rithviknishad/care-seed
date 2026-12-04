// get-care: serves CARE Seed's installer from the latest GitHub release, so that
//
//   curl -fsSL get-care.rithviknishad.dev | sh
//
// runs install.sh. Deploy with "wrangler deploy" in this folder.
const shell = { 'content-type': 'text/plain; charset=utf-8' };

export default {
  async fetch(request, env) {
    const url = new URL(request.url);
    // "curl get-care…" asks over plain HTTP; send it to HTTPS so the script never crosses the network unencrypted.
    if (url.protocol === 'http:') {
      url.protocol = 'https:';
      return Response.redirect(url.toString(), 301);
    }
    const { pathname } = url;
    if (pathname !== '/' && pathname !== '/install.sh') {
      return new Response('Not found. Install CARE Seed with: curl -fsSL get-care.rithviknishad.dev | sh\n', { status: 404, headers: shell });
    }
    const res = await fetch(env.SOURCE, { headers: { 'user-agent': 'get-care' } });
    if (res.ok) {
      return new Response(res.body, { headers: { ...shell, 'cache-control': 'public, max-age=300' } });
    }
    // Still a script, so "| sh" prints the reason instead of running nothing.
    return new Response(
      `#!/bin/sh\necho "care-seed: the installer is not available right now (HTTP ${res.status} from ${env.SOURCE})." >&2\nexit 1\n`,
      { headers: { ...shell, 'cache-control': 'no-store' } },
    );
  },
};
