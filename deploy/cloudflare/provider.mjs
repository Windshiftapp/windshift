// A private outbound service. Only the launcher can give this Worker a
// network binding. Recheck the URL after workerd has parsed the Go request.
export default {
  fetch(request, env) {
    const url = new URL(request.url);
    if (url.protocol !== 'https:' || url.username || url.password || url.port ||
        !env.HOSTS.includes(url.hostname) || request.headers.has('Upgrade') ||
        !['GET', 'HEAD', 'POST', 'PUT', 'PATCH', 'DELETE', 'OPTIONS'].includes(request.method)) {
      return new Response(null, { status: 403 });
    }
    const headers = new Headers(request.headers);
    for (const name of [...headers.keys()]) {
      if (/^(host$|forwarded$|x-real-ip$|cf-|x-forwarded-|proxy-|connection$)/i.test(name)) {
        headers.delete(name);
      }
    }
    // Leave all redirect decisions to the originating Windshift client.
    return env.PUBLIC.fetch(url.href, {
      method: request.method, headers, body: request.body, signal: request.signal, redirect: 'manual',
    });
  },
};
