(function () {
  const KEY_AT = "grimmory.accessToken";
  const KEY_RT = "grimmory.refreshToken";

  function getAccess() { try { return localStorage.getItem(KEY_AT) || ""; } catch (e) { return ""; } }
  function getRefresh() { try { return localStorage.getItem(KEY_RT) || ""; } catch (e) { return ""; } }
  function setTokens(at, rt) {
    try {
      if (at) localStorage.setItem(KEY_AT, at); else localStorage.removeItem(KEY_AT);
      if (rt) localStorage.setItem(KEY_RT, rt);
    } catch (e) {}
  }
  function clearTokens() {
    try { localStorage.removeItem(KEY_AT); localStorage.removeItem(KEY_RT); } catch (e) {}
  }

  async function raw(path, opts) {
    opts = opts || {};
    const headers = Object.assign({}, opts.headers || {});
    const tok = getAccess();
    if (tok && !headers.Authorization) headers.Authorization = "Bearer " + tok;
    if (opts.body && typeof opts.body !== "string" && !(opts.body instanceof FormData)) {
      headers["Content-Type"] = "application/json";
      opts = Object.assign({}, opts, { body: JSON.stringify(opts.body) });
    }
    const res = await fetch(path, Object.assign({}, opts, { headers }));
    return res;
  }

  async function api(path, opts) {
    let res = await raw(path, opts);
    if (res.status === 401 && getRefresh() && path.indexOf("/auth/refresh") < 0) {
      const ok = await refresh();
      if (ok) res = await raw(path, opts);
    }
    if (res.status === 204) return null;
    const text = await res.text();
    let data = null;
    if (text) {
      try { data = JSON.parse(text); } catch (e) { data = text; }
    }
    if (!res.ok) {
      const msg = (data && (data.message || data.error)) || text || (t("unknownError"));
      const err = new Error(msg);
      err.status = res.status;
      err.data = data;
      throw err;
    }
    return data;
  }

  async function refresh() {
    const rt = getRefresh();
    if (!rt) return false;
    try {
      const res = await fetch("/api/v1/auth/refresh", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ refreshToken: rt })
      });
      if (!res.ok) { clearTokens(); return false; }
      const data = await res.json();
      setTokens(data.accessToken, data.refreshToken || rt);
      return true;
    } catch (e) {
      clearTokens();
      return false;
    }
  }

  function media(path) {
    const tok = getAccess();
    if (!tok) return path;
    return path + (path.indexOf("?") >= 0 ? "&" : "?") + "token=" + encodeURIComponent(tok);
  }

  window.API = { api: api, raw: raw, getAccess: getAccess, setTokens: setTokens, clearTokens: clearTokens, media: media };
})();
