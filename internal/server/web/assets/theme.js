'use strict';
// Loaded synchronously in <head>: the theme is set before the first paint.
((root, factory) => {
  const api = factory();
  if (typeof module !== 'undefined' && module.exports) module.exports = api;
  else api.start(root);
})(globalThis, () => {
  const STORAGE = 'personal-memory.theme.v1';
  const CHOICES = ['auto', 'light', 'dark'];
  const NAMES = { auto: 'automatique', light: 'clair', dark: 'sombre' };
  const ICONS = { auto: 'monitor', light: 'sun', dark: 'moon' };

  const validChoice = value => CHOICES.includes(value) ? value : 'auto';
  const nextChoice = choice => CHOICES[(CHOICES.indexOf(validChoice(choice)) + 1) % CHOICES.length];
  const resolveTheme = (choice, systemDark) => validChoice(choice) === 'auto' ? (systemDark ? 'dark' : 'light') : choice;

  function start(window) {
    const { document } = window;
    const system = window.matchMedia('(prefers-color-scheme: dark)');
    let choice = 'auto', button = null;
    try { choice = validChoice(window.localStorage.getItem(STORAGE)); } catch { /* Storage may be unavailable. */ }

    function apply() {
      document.documentElement.dataset.theme = resolveTheme(choice, system.matches);
      if (!button) return;
      const label = `Thème ${NAMES[choice]}. Passer au thème ${NAMES[nextChoice(choice)]}`;
      button.setAttribute('aria-label', label);
      button.title = label;
      button.querySelector('use').setAttribute('href', `#icon-${ICONS[choice]}`);
    }

    apply();
    system.addEventListener('change', apply);
    window.addEventListener('storage', event => {
      if (event.key !== STORAGE && event.key !== null) return;
      choice = validChoice(event.newValue);
      apply();
    });
    document.addEventListener('DOMContentLoaded', () => {
      button = document.getElementById('theme-toggle');
      button.addEventListener('click', () => {
        choice = nextChoice(choice);
        try { window.localStorage.setItem(STORAGE, choice); } catch { /* The choice then lasts for this page only. */ }
        apply();
      });
      apply();
      button.hidden = false;
    });
  }

  return { validChoice, nextChoice, resolveTheme, start };
});
