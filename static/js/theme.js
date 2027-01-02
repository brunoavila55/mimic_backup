// Runs before the first paint, so the page never flashes the other version. Dark is the default.
try {
  if (localStorage.getItem('mimic-theme') === 'light') document.documentElement.dataset.theme = 'light'
} catch {
  /* Storage may be blocked. */
}
