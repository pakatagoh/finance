// Set the preference before the first paint. Only the colour mode is persisted.
(() => {
  const root = document.documentElement;
  const system = window.matchMedia('(prefers-color-scheme: dark)');
  const key = 'finance.theme';
  let choice;
  try { choice = localStorage.getItem(key); } catch { /* Storage is optional. */ }

  function apply() {
    const dark = choice ? choice === 'dark' : system.matches;
    root.dataset.theme = dark ? 'dark' : 'light';
    document.getElementById('theme-toggle')?.setAttribute('aria-pressed', String(dark));
  }
  apply();
  system.addEventListener('change', apply);
  document.addEventListener('DOMContentLoaded', () => {
    const button = document.getElementById('theme-toggle');
    button.hidden = false;
    button.addEventListener('click', () => {
      choice = root.dataset.theme === 'dark' ? 'light' : 'dark';
      apply();
      try { localStorage.setItem(key, choice); } catch { /* Use this page only. */ }
    });
    apply();
    const picker = document.querySelector('.g-month');
    if (picker) {
      document.addEventListener('click', event => {
        if (!picker.contains(event.target)) picker.open = false;
      });
      picker.addEventListener('keydown', event => {
        if (event.key === 'Escape') {
          picker.open = false;
          picker.querySelector('summary').focus();
        }
      });
    }
  });
})();

// The ledger replaces just its results region. Keep the shared navigation in
// sync after a filter change or a browser history restore, not while typing.
document.addEventListener('htmx:after:swap', () => {
  const form = document.querySelector('#transaction-results .tx-filters');
  if (form) {
    const scope = new URLSearchParams();
    for (const key of ['bank', 'currency', 'month']) {
      const value = form.elements.namedItem(key).value;
      if (value) scope.set(key, value);
    }
    for (const link of document.querySelectorAll('.g-nav a')) {
      link.search = scope.toString();
    }
  }
  const notice = document.querySelector('#transaction-detail .tx-notice');
  if (notice) notice.scrollIntoView({block: 'center'});
});
document.addEventListener('htmx:after:history:push', () => {
  if (document.getElementById('transaction-results')) window.scrollTo(0, 0);
});

// An exact day belongs to one month. Switching months returns to the full
// month; clearing a date keeps its month. Delegate across HTMX replacements.
document.addEventListener('change', event => {
  const input = event.target;
  if (!input.matches('.tx-extra-row input[type="month"], .tx-extra-row input[type="date"]')) return;
  const fields = input.form.elements;
  if (input.name === 'date' && input.value) {
    fields.namedItem('month').value = input.value.slice(0, 7);
  } else if (input.name === 'month') {
    fields.namedItem('date').value = '';
  }
});
