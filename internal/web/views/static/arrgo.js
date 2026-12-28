// arrgo UI behaviour: theme switch, "/" search shortcut, dropdown menus, keyboard
// navigation of the live search results, confirmations. No dependencies; htmx does the
// server round trips.
(function () {
  "use strict";
  var root = document.documentElement;

  // --- theme (Light / Dark / System), stored per browser ---
  function applyTheme(t) {
    if (t === "light" || t === "dark") root.dataset.theme = t; else delete root.dataset.theme;
    document.querySelectorAll("[data-theme-set]").forEach(function (b) {
      b.setAttribute("aria-pressed", String(b.dataset.themeSet === (t || "system")));
    });
  }
  function storedTheme() { try { return localStorage.getItem("arrgo-theme") || "system"; } catch (e) { return "system"; } }
  document.addEventListener("click", function (ev) {
    var b = ev.target.closest("[data-theme-set]");
    if (!b) return;
    var t = b.dataset.themeSet;
    try { if (t === "system") localStorage.removeItem("arrgo-theme"); else localStorage.setItem("arrgo-theme", t); } catch (e) {}
    applyTheme(t);
  });

  // --- dropdown menus: <button aria-haspopup="menu" aria-controls="id"> + <div class="menu" id hidden> ---
  function closeMenus(except) {
    document.querySelectorAll("[aria-haspopup=menu][aria-expanded=true]").forEach(function (b) {
      if (b === except) return;
      b.setAttribute("aria-expanded", "false");
      var m = document.getElementById(b.getAttribute("aria-controls"));
      if (m) m.hidden = true;
    });
  }
  document.addEventListener("click", function (ev) {
    var b = ev.target.closest("[aria-haspopup=menu]");
    if (b) {
      ev.preventDefault();
      var m = document.getElementById(b.getAttribute("aria-controls"));
      var open = b.getAttribute("aria-expanded") === "true";
      closeMenus(b);
      b.setAttribute("aria-expanded", String(!open));
      if (m) m.hidden = open;
      return;
    }
    if (!ev.target.closest(".menu")) closeMenus();
    if (!ev.target.closest(".search-wrap")) hideResults();
  });

  // --- live search ---
  function results() { return document.getElementById("live-results"); }
  function hideResults() {
    var r = results();
    if (r && !r.hidden) { r.hidden = true; var q = document.getElementById("q"); if (q) q.setAttribute("aria-expanded", "false"); }
  }
  function rows() { var r = results(); return r && !r.hidden ? Array.prototype.slice.call(r.querySelectorAll(".dd-row")) : []; }
  document.addEventListener("htmx:afterSwap", function (ev) {
    if (ev.detail.target && ev.detail.target.id === "live-results") {
      var r = results(), q = document.getElementById("q");
      r.hidden = r.innerHTML.trim() === "";
      if (q) q.setAttribute("aria-expanded", String(!r.hidden));
    }
  });
  document.addEventListener("keydown", function (ev) {
    var t = ev.target, typing = t && (t.tagName === "INPUT" || t.tagName === "TEXTAREA" || t.tagName === "SELECT" || t.isContentEditable);
    if (ev.key === "/" && !typing && !ev.ctrlKey && !ev.metaKey && !ev.altKey) {
      var q = document.getElementById("q");
      if (q) { ev.preventDefault(); q.focus(); q.select(); }
      return;
    }
    if (ev.key === "Escape") { closeMenus(); hideResults(); return; }
    if (!t || t.id !== "q") return;
    var list = rows();
    if (!list.length) return;
    var i = list.findIndex(function (r) { return r.getAttribute("aria-selected") === "true"; });
    if (ev.key === "ArrowDown" || ev.key === "ArrowUp") {
      ev.preventDefault();
      if (i >= 0) list[i].setAttribute("aria-selected", "false");
      i = ev.key === "ArrowDown" ? (i + 1) % list.length : (i <= 0 ? list.length - 1 : i - 1);
      list[i].setAttribute("aria-selected", "true");
      list[i].scrollIntoView({ block: "nearest" });
    } else if (ev.key === "Enter" && i >= 0) {
      ev.preventDefault();
      var a = list[i].matches("a") ? list[i] : list[i].querySelector("a");
      var b = list[i].querySelector("button[type=submit]");
      if (a) window.location.href = a.href;
      else if (b) b.click(); // a title not in the library: download / want it / request it
    }
  });

  // --- confirmations: <form data-confirm="Delete X?"> ---
  document.addEventListener("submit", function (ev) {
    var msg = ev.target.dataset && ev.target.dataset.confirm;
    if (msg && !window.confirm(msg)) ev.preventDefault();
  }, true);

  // --- filters that apply at once: <select data-autosubmit form="..."> ---
  document.addEventListener("change", function (ev) {
    var el = ev.target;
    if (!el.matches || !el.matches("[data-autosubmit]")) return;
    var f = el.form;
    if (f) (f.requestSubmit ? f.requestSubmit() : f.submit());
  });

  // --- lines that open what is under them (a series in Available):
  //     <button class="gtoggle" aria-controls="id" aria-expanded="false"> shows and hides #id;
  //     htmx loads its content on the first click ---
  document.addEventListener("click", function (ev) {
    var b = ev.target.closest && ev.target.closest(".gtoggle");
    if (!b) return;
    var t = document.getElementById(b.getAttribute("aria-controls"));
    if (!t) return;
    var open = b.getAttribute("aria-expanded") !== "true";
    b.setAttribute("aria-expanded", open ? "true" : "false");
    t.hidden = !open;
  });

  // --- naming variables: <button data-naming-insert="{title}" data-naming-target="id"> puts
  //     the variable at the cursor of #id and asks htmx for the new preview ---
  document.addEventListener("click", function (ev) {
    var b = ev.target.closest && ev.target.closest("[data-naming-insert]");
    if (!b) return;
    var input = document.getElementById(b.dataset.namingTarget);
    if (!input) return;
    var v = b.dataset.namingInsert;
    if (!input.value && input.placeholder) input.value = input.placeholder; // start from the default
    var at = input.selectionStart == null ? input.value.length : input.selectionStart;
    var end = input.selectionEnd == null ? at : input.selectionEnd;
    input.value = input.value.slice(0, at) + v + input.value.slice(end);
    input.focus();
    input.setSelectionRange(at + v.length, at + v.length);
    if (window.htmx) window.htmx.trigger(input, "naming-insert");
  });

  // --- what used to be inline handlers (the CSP allows no inline scripts) ---
  // <input data-shows="id">: #id is shown while it is checked; data-hides: hidden while checked.
  document.addEventListener("change", function (ev) {
    var el = ev.target;
    if (!el.dataset) return;
    var show = el.dataset.shows && document.getElementById(el.dataset.shows);
    if (show) show.hidden = !el.checked;
    var hide = el.dataset.hides && document.getElementById(el.dataset.hides);
    if (hide) hide.hidden = el.checked;
  });
  // <button data-fill="id" data-value="v">: puts v in the input #id (a folder chosen).
  document.addEventListener("click", function (ev) {
    var b = ev.target.closest && ev.target.closest("[data-fill]");
    if (!b) return;
    var input = document.getElementById(b.dataset.fill);
    if (input) { input.value = b.dataset.value || ""; input.dispatchEvent(new Event("change", { bubbles: true })); }
  }, true);
  // <button data-remove-closest=".fs">: removes that ancestor.
  document.addEventListener("click", function (ev) {
    var b = ev.target.closest && ev.target.closest("[data-remove-closest]");
    if (!b) return;
    var t = b.closest(b.dataset.removeClosest);
    if (t) t.remove();
  });
  // <img data-noimg>: a poster that fails to load leaves the "no image" look of its link.
  function noImage(img) { if (img.parentNode) img.parentNode.classList.add("noimg"); img.remove(); }
  document.addEventListener("error", function (ev) {
    var img = ev.target;
    if (img.tagName === "IMG" && img.hasAttribute("data-noimg")) noImage(img);
  }, true);
  // Polling (hx-trigger="every 5s" data-poll-visible) only while the tab is visible.
  document.addEventListener("htmx:beforeRequest", function (ev) {
    var el = ev.detail && ev.detail.elt;
    if (el && el.hasAttribute && el.hasAttribute("data-poll-visible") && document.visibilityState !== "visible") ev.preventDefault();
  });

  // --- feedback on every button: pressed, with a spinner, until the answer arrives ---
  // A form sent the classic way (not cancelled by data-confirm), an htmx request started by a
  // button, a link styled as a button: the element gets .is-busy and aria-busy. It is not
  // disabled (a disabled submit button would not send its name), it only takes no more
  // clicks. Polling and live search (sections, inputs) are not buttons and get nothing.
  var BUSY_SEL = "button, .btn, .seg a";
  function setBusy(el) {
    if (!el || !el.classList || el.classList.contains("is-busy")) return;
    el.classList.add("is-busy");
    el.setAttribute("aria-busy", "true");
    // A download or an answer that never replaces the page: back to normal after a while.
    setTimeout(function () { clearBusy(el); }, 20000);
  }
  function clearBusy(el) {
    if (!el || !el.classList) return;
    el.classList.remove("is-busy");
    el.removeAttribute("aria-busy");
  }
  function submitterOf(form, ev) {
    var s = ev && ev.submitter;
    if (s && s.matches && s.matches(BUSY_SEL)) return s;
    return form.querySelector && form.querySelector("button[type=submit], button:not([type])");
  }
  document.addEventListener("submit", function (ev) {
    if (ev.defaultPrevented) return; // cancelled, or htmx sends it (htmx:beforeRequest below)
    var b = submitterOf(ev.target, ev);
    if (b && b.classList.contains("is-busy")) { ev.preventDefault(); return; } // a second click
    setBusy(b);
  });
  function htmxBusyTarget(ev) {
    var el = ev.detail && ev.detail.elt;
    if (!el || !el.matches) return null;
    if (el.matches("form")) {
      var t = ev.detail.requestConfig && ev.detail.requestConfig.triggeringEvent;
      return submitterOf(el, t);
    }
    return el.matches(BUSY_SEL) ? el : null;
  }
  document.addEventListener("htmx:beforeRequest", function (ev) {
    if (ev.defaultPrevented) return;
    var b = htmxBusyTarget(ev);
    if (b) { setBusy(b); ev.detail.elt._arrgoBusy = b; }
  });
  document.addEventListener("htmx:afterRequest", function (ev) {
    var el = ev.detail && ev.detail.elt;
    if (el && el._arrgoBusy) { clearBusy(el._arrgoBusy); el._arrgoBusy = null; }
  });
  document.addEventListener("click", function (ev) {
    var a = ev.target.closest && ev.target.closest("a.btn, .seg a");
    if (!a || ev.defaultPrevented || ev.button !== 0 || ev.metaKey || ev.ctrlKey || ev.shiftKey || ev.altKey) return;
    if (a.hasAttribute("hx-get") || a.target === "_blank" || a.hasAttribute("download")) return; // htmx marks it itself
    var href = a.getAttribute("href") || "";
    if (href === "" || href.charAt(0) === "#" || a.href === window.location.href) return;
    setBusy(a);
  });
  // Coming back with the browser's Back button shows the page as it was left.
  window.addEventListener("pageshow", function (ev) {
    if (ev.persisted) document.querySelectorAll(".is-busy").forEach(clearBusy);
  });

  document.addEventListener("DOMContentLoaded", function () {
    applyTheme(storedTheme());
    document.querySelectorAll("img[data-noimg]").forEach(function (img) {
      if (img.complete && img.naturalWidth === 0) noImage(img); // failed before this script ran
    });
  });
})();
