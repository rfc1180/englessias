'use strict';
const input = document.getElementById('phrase');
const form = document.getElementById('lookup');
const output = document.getElementById('output');
const caption = document.getElementById('caption');
const rows = [...document.querySelectorAll('.entry')];
const terms = new Map(rows.map(row => [row.querySelector('a').textContent, row]));
const buttons = document.querySelectorAll('.choices button');
let worker;
let version = 0;
let timer;

function show(names) {
  caption.textContent = names.length ? 'Подсказка для агента' : 'Нет совпадений';
  output.replaceChildren();
  if (!names.length) {
    output.textContent = 'Агент получит исходную фразу без подсказки.';
    return;
  }
  for (const name of names) {
    const entry = terms.get(name);
    const result = document.createElement('div');
    const title = document.createElement('strong');
    title.textContent = name;
    const docs = entry.querySelector('a').cloneNode(false);
    docs.textContent = 'Документация ' + name + ' ↗';
    result.append(title, ' — ' + entry.querySelector('.definition').textContent,
                  document.createElement('br'), docs);
    output.append(result);
  }
}

function failed() {
  clearTimeout(timer);
  if (worker) worker.terminate();
  worker = null;
  caption.textContent = 'Проверка недоступна';
  output.textContent = 'Попробуйте ещё раз или найдите термин в списке ниже.';
}

function check() {
  fit();
  const phrase = input.value.trim();
  const id = ++version;
  clearTimeout(timer);
  if (!phrase) {
    caption.textContent = 'Ваша фраза';
    output.textContent = 'Введите текст или выберите пример.';
    input.focus();
    return;
  }
  caption.textContent = 'Проверка';
  output.textContent = worker ? 'Ищем совпадения…' : 'Загружаем словарь и программу…';
  try {
    if (!worker) {
      worker = new Worker('lookup.js');
      worker.onerror = failed;
      worker.onmessage = ({data}) => {
        if (data.id !== version) return;
        clearTimeout(timer);
        if (!Array.isArray(data.names)) return failed();
        show(data.names);
      };
    }
    timer = setTimeout(failed, 35000);
    worker.postMessage({id, phrase});
  } catch {
    failed();
  }
}

form.addEventListener('submit', event => {
  event.preventDefault();
  check();
});
function fit() {
  input.style.height = 'auto';
  input.style.height = input.scrollHeight + 'px';
}
window.addEventListener('resize', fit);
input.addEventListener('keydown', event => {
  if (event.key === 'Enter' && !event.isComposing && !event.shiftKey) {
    event.preventDefault();
    check();
  }
});
input.addEventListener('input', () => {
  fit();
  ++version;
  clearTimeout(timer);
  caption.textContent = 'Ваша фраза';
  output.textContent = 'Нажмите Enter или стрелку, чтобы увидеть подсказку.';
});
for (const button of buttons) {
  button.disabled = false;
  button.addEventListener('click', () => {
    input.value = button.textContent;
    check();
  });
}
input.disabled = false;
form.querySelector('button').disabled = false;

const query = document.getElementById('filter');
const normal = s => s.toLowerCase().replaceAll('ё','е').replace(/[-\s.]+/g,'');
const text = rows.map(row => normal(row.textContent));
query.addEventListener('input', () => {
  const needle = normal(query.value);
  rows.forEach((row, i) => { row.hidden = !text[i].includes(needle); });
  for (const pack of document.querySelectorAll('.pack')) {
    pack.hidden = !pack.querySelector('.entry:not([hidden])');
    document.querySelector('.jump a[href="#' + pack.id + '"]').hidden = pack.hidden;
  }
  document.querySelector('.jump').hidden = document.querySelectorAll('.pack:not([hidden])').length < 2;
  document.getElementById('empty').hidden = rows.some(row => !row.hidden);
});
document.getElementById('searchbox').hidden = false;
