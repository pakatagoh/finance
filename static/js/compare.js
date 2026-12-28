// The server enforces the same limit and prevents overlapping bank totals.
(() => {
  const picker = document.getElementById('ov-lines');
  if (!picker) return;
  const limit = Number(picker.dataset.limit);
  const boxes = [...picker.querySelectorAll('input[name=line]')];
  const count = picker.querySelector('[aria-live]');
  function refresh() {
    const selected = boxes.filter(box => box.checked);
    count.textContent = `${selected.length}/${limit}`;
    for (const box of boxes) {
      const group = box.closest('fieldset');
      // A whole bank can always replace its methods, or vice versa.
      const replace = box.closest('.ov-whole') ? '.ov-option input:checked' : '.ov-whole input:checked';
      box.disabled = !box.checked && selected.length >= limit && !group.querySelector(replace);
    }
  }
  picker.addEventListener('change', event => {
    const box = event.target;
    if (box.checked) {
      const group = box.closest('fieldset');
      if (box.closest('.ov-whole')) {
        for (const method of group.querySelectorAll('.ov-option:not(.ov-whole) input')) method.checked = false;
      } else {
        group.querySelector('.ov-whole input').checked = false;
      }
    }
    refresh();
  });
  // Dismissing the picker without applying discards draft changes.
  picker.addEventListener('beforetoggle', event => {
    if (event.newState === 'open') {
      picker.reset();
      refresh();
    }
  });
  refresh();
})();

// Touch screens don't expose SVG titles reliably. Reuse the server-formatted
// table cells for the selected date; never recompute amounts in the browser.
(() => {
  const panel = document.querySelector('.ov-comparing');
  if (!panel) return;
  const readout = panel.querySelector('.ov-readout');
  const label = readout.querySelector('span');
  const reset = readout.querySelector('button');
  const hint = label.textContent;
  const values = [...panel.querySelectorAll('.ov-lines-key b')];
  const totals = values.map(value => value.textContent);
  const rows = panel.querySelectorAll('tbody tr');
  const daily = document.querySelector('.ov-plot-switch a:last-child').classList.contains('active');
  let active;
  function inspect(hit, index) {
    active?.classList.remove('ov-inspecting');
    active = hit === active ? null : hit;
    active?.classList.add('ov-inspecting');
    label.textContent = active ? (daily ? 'On ' : 'Through ') + active.dataset.date : hint;
    reset.hidden = !active;
    values.forEach((value, i) => {
      value.textContent = active ? rows[index].cells[i + 1].textContent : totals[i];
    });
  }
  document.querySelectorAll('.ov-plot-hit').forEach((hit, i) => {
    hit.addEventListener('click', () => inspect(hit, i));
  });
  reset.addEventListener('click', () => inspect(null));
  readout.hidden = false;
})();
