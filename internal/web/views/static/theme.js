// The chosen theme, applied before the page paints (a file of its own: the CSP allows no
// inline scripts).
try { var t = localStorage.getItem("arrgo-theme"); if (t === "light" || t === "dark") document.documentElement.dataset.theme = t; } catch (e) {}
