/* Light, dark or automatic (follow the device). Loaded as a classic script in <head>, before
 * the stylesheets, so a saved choice applies before the first paint and the page never
 * flashes the other scheme. The only place the choice is read, stored and applied; the app
 * uses it through src/lib/colorScheme.ts.
 *
 * It is a purely visual preference of this browser, so it stays in localStorage
 * (CLAUDE.md: only purely visual preferences may stay in the browser).
 */
(function () {
  var KEY = "melechet.color-scheme";
  var EVENT = "colorschemechange";
  var root = document.documentElement;

  function read() {
    try {
      var v = localStorage.getItem(KEY);
      return v === "light" || v === "dark" ? v : "auto";
    } catch (e) {
      return "auto";
    }
  }

  // The browser bar colour: the theme-color tags carry one colour per device scheme; a
  // chosen scheme uses its own colour for both (tokens.css provides --theme-color).
  function syncThemeColor(pref) {
    var tags = document.querySelectorAll('meta[name="theme-color"]');
    var chosen = pref === "auto" ? "" : getComputedStyle(root).getPropertyValue("--theme-color").trim();
    for (var i = 0; i < tags.length; i++) {
      var tag = tags[i];
      if (!tag.dataset.auto) tag.dataset.auto = tag.content;
      tag.content = chosen || tag.dataset.auto;
    }
  }

  function apply(pref) {
    if (pref === "auto") root.removeAttribute("data-theme");
    else root.setAttribute("data-theme", pref);
  }

  window.colorScheme = {
    get: read,
    set: function (pref) {
      try {
        if (pref === "auto") localStorage.removeItem(KEY);
        else localStorage.setItem(KEY, pref);
      } catch (e) {
        /* storage unavailable: the choice lasts for this visit only */
      }
      apply(pref);
      syncThemeColor(pref);
      window.dispatchEvent(new CustomEvent(EVENT, { detail: pref }));
    },
    EVENT: EVENT,
  };

  apply(read());
  // The tags and the stylesheet exist once the document has loaded.
  document.addEventListener("DOMContentLoaded", function () {
    syncThemeColor(read());
  });
  // Another tab changed it.
  window.addEventListener("storage", function (e) {
    if (e.key === KEY) window.colorScheme.set(read());
  });
})();
