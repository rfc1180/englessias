const samples = document.querySelectorAll('[data-sample]');
for (const button of samples) {
  button.addEventListener('click', () => {
    for (const row of samples) row.setAttribute('aria-pressed', String(row === button));
    const silent = button.dataset.sample === '3';
    document.getElementById('hit').hidden = silent;
    document.getElementById('silent').hidden = !silent;
  });
}
const notice = document.getElementById('status');
const russian = document.documentElement.lang === 'ru';
let clearNotice;
for (const button of document.querySelectorAll('[data-copy]')) {
  button.addEventListener('click', async () => {
    const code = button.previousElementSibling;
    try {
      await navigator.clipboard.writeText(code.textContent);
      notice.textContent = russian ? 'Скопировано' : 'Copied';
    } catch {
      const range = document.createRange();
      range.selectNodeContents(code);
      const selection = getSelection();
      selection.removeAllRanges();
      selection.addRange(range);
      notice.textContent = russian ? 'Скопируйте выделенный текст' : 'Copy the selected text';
    }
    clearTimeout(clearNotice);
    clearNotice = setTimeout(() => { notice.textContent = ''; }, 2300);
  });
}
