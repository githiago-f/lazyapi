// Web/Node globals the script runtime (goja) lacks, so code written for
// browsers or bundled from CDNs runs unchanged: timers, queueMicrotask,
// atob/btoa, TextEncoder/TextDecoder, URL/URLSearchParams, structuredClone,
// crypto.getRandomValues/randomUUID, performance.now. Runs before the prelude.
(function (native) {
  "use strict";
  var g = this || (0, eval)("this");

  function define(name, value) {
    if (typeof g[name] === "undefined") {
      Object.defineProperty(g, name, { value: value, writable: true, configurable: true, enumerable: false });
    }
  }

  define("globalThis", g);
  define("self", g);
  define("global", g);

  // ----------------------------------------------------------------- timers
  // Fired by the Go event loop: a script waits for its timers (and for the
  // promises returned by before/after and async tests) before it ends.
  define("setTimeout", function (fn) {
    return native.setTimeout.apply(null, arguments);
  });
  define("setInterval", function (fn) {
    return native.setInterval.apply(null, arguments);
  });
  define("setImmediate", function (fn) {
    var args = [fn, 0].concat(Array.prototype.slice.call(arguments, 1));
    return native.setTimeout.apply(null, args);
  });
  define("clearTimeout", function (id) { native.clearTimer(id); });
  define("clearInterval", function (id) { native.clearTimer(id); });
  define("clearImmediate", function (id) { native.clearTimer(id); });
  define("queueMicrotask", function (fn) {
    if (typeof fn !== "function") throw new TypeError("queueMicrotask: callback must be a function");
    Promise.resolve().then(fn);
  });

  // ------------------------------------------------------------ performance
  define("performance", { now: function () { return native.now(); }, timeOrigin: Date.now() - native.now() });

  // ------------------------------------------------------------- atob/btoa
  var B64 = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
  define("btoa", function (input) {
    var s = String(input), out = "";
    for (var i = 0; i < s.length; i += 3) {
      var a = s.charCodeAt(i), b = s.charCodeAt(i + 1), c = s.charCodeAt(i + 2);
      if (a > 255 || b > 255 || c > 255) {
        throw new Error("btoa: the string contains characters outside of the Latin1 range");
      }
      out += B64[a >> 2] + B64[((a & 3) << 4) | (b >> 4 || 0)] +
        (i + 1 < s.length ? B64[((b & 15) << 2) | (c >> 6 || 0)] : "=") +
        (i + 2 < s.length ? B64[c & 63] : "=");
    }
    return out;
  });
  define("atob", function (input) {
    var s = String(input).replace(/[\t\n\f\r ]+/g, "");
    if (s.length % 4 === 0) s = s.replace(/==?$/, "");
    if (s.length % 4 === 1 || /[^A-Za-z0-9+/]/.test(s)) {
      throw new Error("atob: the string to be decoded is not correctly encoded");
    }
    var out = "", bits = 0, acc = 0;
    for (var i = 0; i < s.length; i++) {
      acc = (acc << 6) | B64.indexOf(s[i]);
      bits += 6;
      if (bits >= 8) {
        bits -= 8;
        out += String.fromCharCode((acc >> bits) & 255);
      }
    }
    return out;
  });

  // --------------------------------------------------- TextEncoder/Decoder
  function TextEncoder() {}
  Object.defineProperty(TextEncoder.prototype, "encoding", { get: function () { return "utf-8"; } });
  TextEncoder.prototype.encode = function (input) {
    var s = input === undefined ? "" : String(input), bytes = [];
    for (var i = 0; i < s.length; i++) {
      var cp = s.codePointAt(i);
      if (cp > 0xffff) i++;
      else if (cp >= 0xd800 && cp <= 0xdfff) cp = 0xfffd; // lone surrogate
      if (cp <= 0x7f) bytes.push(cp);
      else if (cp <= 0x7ff) bytes.push(0xc0 | (cp >> 6), 0x80 | (cp & 63));
      else if (cp <= 0xffff) bytes.push(0xe0 | (cp >> 12), 0x80 | ((cp >> 6) & 63), 0x80 | (cp & 63));
      else bytes.push(0xf0 | (cp >> 18), 0x80 | ((cp >> 12) & 63), 0x80 | ((cp >> 6) & 63), 0x80 | (cp & 63));
    }
    return new Uint8Array(bytes);
  };
  TextEncoder.prototype.encodeInto = function (s, dest) {
    var bytes = this.encode(s), n = Math.min(bytes.length, dest.length);
    dest.set(bytes.subarray(0, n));
    return { read: String(s).length, written: n };
  };
  define("TextEncoder", TextEncoder);

  function toBytes(input) {
    if (input === undefined || input === null) return new Uint8Array(0);
    if (input instanceof Uint8Array) return input;
    if (input instanceof ArrayBuffer) return new Uint8Array(input);
    if (ArrayBuffer.isView(input)) return new Uint8Array(input.buffer, input.byteOffset, input.byteLength);
    throw new TypeError("TextDecoder.decode: expected an ArrayBuffer or a typed array");
  }
  function TextDecoder(label, options) {
    var enc = String(label === undefined ? "utf-8" : label).toLowerCase();
    if (enc !== "utf-8" && enc !== "utf8" && enc !== "unicode-1-1-utf-8") {
      throw new RangeError("TextDecoder: only utf-8 is supported, got " + label);
    }
    this.fatal = !!(options && options.fatal);
    this.ignoreBOM = !!(options && options.ignoreBOM);
  }
  Object.defineProperty(TextDecoder.prototype, "encoding", { get: function () { return "utf-8"; } });
  TextDecoder.prototype.decode = function (input) {
    var b = toBytes(input), out = "", i = 0, fatal = this.fatal;
    if (!this.ignoreBOM && b[0] === 0xef && b[1] === 0xbb && b[2] === 0xbf) i = 3;
    function bad() {
      if (fatal) throw new TypeError("TextDecoder: invalid utf-8 data");
      return 0xfffd;
    }
    while (i < b.length) {
      var c = b[i++], cp, need = 0, min = 0;
      if (c < 0x80) { out += String.fromCharCode(c); continue; }
      if (c >= 0xc2 && c <= 0xdf) { cp = c & 0x1f; need = 1; min = 0x80; }
      else if (c >= 0xe0 && c <= 0xef) { cp = c & 0x0f; need = 2; min = 0x800; }
      else if (c >= 0xf0 && c <= 0xf4) { cp = c & 0x07; need = 3; min = 0x10000; }
      else { out += String.fromCodePoint(bad()); continue; }
      var ok = true;
      for (var k = 0; k < need; k++) {
        if (i >= b.length || (b[i] & 0xc0) !== 0x80) { ok = false; break; }
        cp = (cp << 6) | (b[i++] & 0x3f);
      }
      if (!ok || cp < min || cp > 0x10ffff || (cp >= 0xd800 && cp <= 0xdfff)) cp = bad();
      out += String.fromCodePoint(cp);
    }
    return out;
  };
  define("TextDecoder", TextDecoder);

  // ----------------------------------------------------------------- crypto
  var crypto = g.crypto || {};
  if (!crypto.getRandomValues) {
    crypto.getRandomValues = function (arr) {
      if (!ArrayBuffer.isView(arr) || arr instanceof Float32Array || arr instanceof Float64Array) {
        throw new TypeError("crypto.getRandomValues: expected an integer typed array");
      }
      if (arr.byteLength > 65536) throw new RangeError("crypto.getRandomValues: at most 65536 bytes");
      var bytes = native.randomBytes(arr.byteLength);
      new Uint8Array(arr.buffer, arr.byteOffset, arr.byteLength).set(bytes);
      return arr;
    };
  }
  if (!crypto.randomUUID) {
    crypto.randomUUID = function () { return native.randomUUID(); };
  }
  define("crypto", crypto);

  // -------------------------------------------------------- structuredClone
  define("structuredClone", function structuredClone(value) {
    var seen = new Map();
    function clone(v) {
      if (v === null || typeof v !== "object") {
        if (typeof v === "function" || typeof v === "symbol") {
          throw new Error("structuredClone: " + typeof v + " could not be cloned");
        }
        return v;
      }
      if (seen.has(v)) return seen.get(v);
      var out;
      if (v instanceof Date) out = new Date(v.getTime());
      else if (v instanceof RegExp) out = new RegExp(v.source, v.flags);
      else if (v instanceof ArrayBuffer) out = v.slice(0);
      else if (ArrayBuffer.isView(v)) out = new v.constructor(v);
      else if (v instanceof Map) {
        out = new Map(); seen.set(v, out);
        v.forEach(function (val, key) { out.set(clone(key), clone(val)); });
        return out;
      } else if (v instanceof Set) {
        out = new Set(); seen.set(v, out);
        v.forEach(function (val) { out.add(clone(val)); });
        return out;
      } else if (v instanceof Error) {
        out = new v.constructor(v.message);
      } else if (Array.isArray(v)) {
        out = []; seen.set(v, out);
        for (var i = 0; i < v.length; i++) out[i] = clone(v[i]);
        return out;
      } else {
        out = {}; seen.set(v, out);
        Object.keys(v).forEach(function (k) { out[k] = clone(v[k]); });
        return out;
      }
      seen.set(v, out);
      return out;
    }
    return clone(value);
  });

  // ------------------------------------------------------- URLSearchParams
  function encodeParam(s) {
    return encodeURIComponent(s).replace(/%20/g, "+").replace(/[!'()~]/g, function (c) {
      return "%" + c.charCodeAt(0).toString(16).toUpperCase();
    });
  }
  function decodeParam(s) {
    try { return decodeURIComponent(s.replace(/\+/g, " ")); } catch (e) { return s; }
  }
  function URLSearchParams(init) {
    Object.defineProperty(this, "_list", { value: [], writable: true });
    Object.defineProperty(this, "_url", { value: null, writable: true });
    if (init === undefined || init === null) return;
    if (init instanceof URLSearchParams) {
      this._list = init._list.map(function (p) { return [p[0], p[1]]; });
    } else if (typeof init === "object") {
      var self = this;
      if (typeof init[Symbol.iterator] === "function") {
        for (var it = init[Symbol.iterator](), r = it.next(); !r.done; r = it.next()) {
          var pair = Array.from(r.value);
          if (pair.length !== 2) throw new TypeError("URLSearchParams: each pair must have two items");
          self._list.push([String(pair[0]), String(pair[1])]);
        }
      } else {
        Object.keys(init).forEach(function (k) { self._list.push([k, String(init[k])]); });
      }
    } else {
      this._parse(String(init));
    }
  }
  URLSearchParams.prototype._parse = function (s) {
    var list = [];
    s.replace(/^\?/, "").split("&").forEach(function (part) {
      if (!part) return;
      var i = part.indexOf("=");
      list.push(i < 0 ? [decodeParam(part), ""] : [decodeParam(part.slice(0, i)), decodeParam(part.slice(i + 1))]);
    });
    this._list = list;
  };
  URLSearchParams.prototype._changed = function () {
    if (this._url) this._url._setQuery(this.toString());
  };
  URLSearchParams.prototype.append = function (k, v) { this._list.push([String(k), String(v)]); this._changed(); };
  URLSearchParams.prototype["delete"] = function (k, v) {
    k = String(k);
    this._list = this._list.filter(function (p) { return p[0] !== k || (v !== undefined && p[1] !== String(v)); });
    this._changed();
  };
  URLSearchParams.prototype.get = function (k) {
    k = String(k);
    for (var i = 0; i < this._list.length; i++) if (this._list[i][0] === k) return this._list[i][1];
    return null;
  };
  URLSearchParams.prototype.getAll = function (k) {
    k = String(k);
    return this._list.filter(function (p) { return p[0] === k; }).map(function (p) { return p[1]; });
  };
  URLSearchParams.prototype.has = function (k, v) {
    k = String(k);
    return this._list.some(function (p) { return p[0] === k && (v === undefined || p[1] === String(v)); });
  };
  URLSearchParams.prototype.set = function (k, v) {
    k = String(k); v = String(v);
    var found = false;
    this._list = this._list.filter(function (p) {
      if (p[0] !== k) return true;
      if (found) return false;
      found = true; p[1] = v; return true;
    });
    if (!found) this._list.push([k, v]);
    this._changed();
  };
  URLSearchParams.prototype.sort = function () {
    this._list = this._list.map(function (p, i) { return [p, i]; }).sort(function (a, b) {
      return a[0][0] < b[0][0] ? -1 : a[0][0] > b[0][0] ? 1 : a[1] - b[1];
    }).map(function (x) { return x[0]; });
    this._changed();
  };
  URLSearchParams.prototype.forEach = function (fn, thisArg) {
    var self = this;
    this._list.slice().forEach(function (p) { fn.call(thisArg, p[1], p[0], self); });
  };
  URLSearchParams.prototype.toString = function () {
    return this._list.map(function (p) { return encodeParam(p[0]) + "=" + encodeParam(p[1]); }).join("&");
  };
  URLSearchParams.prototype.entries = function () {
    return this._list.map(function (p) { return [p[0], p[1]]; })[Symbol.iterator]();
  };
  URLSearchParams.prototype.keys = function () { return this._list.map(function (p) { return p[0]; })[Symbol.iterator](); };
  URLSearchParams.prototype.values = function () { return this._list.map(function (p) { return p[1]; })[Symbol.iterator](); };
  URLSearchParams.prototype[Symbol.iterator] = URLSearchParams.prototype.entries;
  Object.defineProperty(URLSearchParams.prototype, "size", { get: function () { return this._list.length; } });
  define("URLSearchParams", URLSearchParams);

  // -------------------------------------------------------------------- URL
  // Parsing and serialization are done by Go's net/url (native.parseURL).
  function URL(href, base) {
    var parts = native.parseURL(String(href), base === undefined ? "" : String(base));
    Object.defineProperty(this, "_p", { value: parts, writable: true });
    var sp = new URLSearchParams(parts.search);
    sp._url = this;
    Object.defineProperty(this, "_sp", { value: sp, writable: true });
  }
  URL.canParse = function (href, base) {
    try { new URL(href, base); return true; } catch (e) { return false; }
  };
  URL.parse = function (href, base) {
    try { return new URL(href, base); } catch (e) { return null; }
  };
  URL.prototype._setQuery = function (q) { this._p.search = q ? "?" + q : ""; };
  URL.prototype._reparse = function (href) {
    this._p = native.parseURL(href, "");
    this._sp._parse(this._p.search);
  };
  function prop(name, get, set) {
    Object.defineProperty(URL.prototype, name, { get: get, set: set, enumerable: true, configurable: true });
  }
  prop("href", function () {
    var p = this._p, auth = "";
    if (p.username || p.password) auth = p.username + (p.password ? ":" + p.password : "") + "@";
    var slashes = p.host || p.protocol === "file:" ? "//" : "";
    return p.protocol + slashes + auth + p.host + p.pathname + p.search + p.hash;
  }, function (v) { this._reparse(String(v)); });
  prop("origin", function () {
    return /^(https?|wss?|ftp):$/.test(this._p.protocol) ? this._p.protocol + "//" + this._p.host : "null";
  });
  prop("protocol", function () { return this._p.protocol; }, function (v) {
    v = String(v).replace(/:.*$/, "");
    if (v) this._p.protocol = v.toLowerCase() + ":";
  });
  prop("username", function () { return this._p.username; }, function (v) { this._p.username = encodeURIComponent(String(v)); });
  prop("password", function () { return this._p.password; }, function (v) { this._p.password = encodeURIComponent(String(v)); });
  prop("host", function () { return this._p.host; }, function (v) {
    var m = String(v).split(":");
    this._p.hostname = m[0].toLowerCase();
    this._p.port = m[1] || "";
    this._p.host = this._p.hostname + (this._p.port ? ":" + this._p.port : "");
  });
  prop("hostname", function () { return this._p.hostname; }, function (v) {
    this._p.hostname = String(v).toLowerCase();
    this._p.host = this._p.hostname + (this._p.port ? ":" + this._p.port : "");
  });
  prop("port", function () { return this._p.port; }, function (v) {
    this._p.port = String(v);
    this._p.host = this._p.hostname + (this._p.port ? ":" + this._p.port : "");
  });
  prop("pathname", function () { return this._p.pathname; }, function (v) {
    v = String(v);
    this._p.pathname = encodeURI(v.charAt(0) === "/" ? v : "/" + v).replace(/%25([0-9A-Fa-f]{2})/g, "%$1");
  });
  prop("search", function () { return this._p.search === "?" ? "" : this._p.search; }, function (v) {
    v = String(v).replace(/^\?/, "");
    this._sp._parse(v);
    this._p.search = v ? "?" + v : "";
  });
  prop("searchParams", function () { return this._sp; });
  prop("hash", function () { return this._p.hash === "#" ? "" : this._p.hash; }, function (v) {
    v = String(v).replace(/^#/, "");
    this._p.hash = v ? "#" + encodeURI(v) : "";
  });
  URL.prototype.toString = function () { return this.href; };
  URL.prototype.toJSON = function () { return this.href; };
  define("URL", URL);
}).call(this, __lazyapi_polyfills);
