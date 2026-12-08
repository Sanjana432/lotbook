const get = (id) => document.getElementById(id);
const status = get('status');
const sample = get('example');
const loadButton = sample.querySelector('button');
const replay = get('replay');
const sales = get('sales');
const digits = new Intl.NumberFormat('en-US');
let active;

function node(tag, text) {
  const element = document.createElement(tag);
  if (text !== undefined) element.textContent = text;
  return element;
}

function money(value) {
  const cents = BigInt(value);
  const absolute = cents < 0n ? -cents : cents;
  return (cents < 0n ? '−$' : '$') + digits.format(absolute / 100n) + '.' + String(absolute % 100n).padStart(2, '0');
}

function row(values) {
  const element = node('tr');
  const first = node('th', values[0]);
  first.scope = 'row';
  element.append(first, ...values.slice(1).map((text) => node('td', text)));
  return element;
}

async function request(path, options) {
  const response = await fetch(path, options);
  const data = await response.json();
  if (!response.ok) throw new Error(data.error || 'The ledger service rejected this request.');
  return data;
}

function showSale() {
  const sale = active.sales.find(({ id }) => id === sales.value);
  get('allocations').replaceChildren(...(sale
    ? sale.allocations.map((part) => row([part.lot, digits.format(part.quantity), money(part.basisCents)]))
    : [row(['No sales recorded', '—', '—'])]));
}

function render(report) {
  active = report;
  get('summary').replaceChildren(...Object.entries({
    'Realized gain or loss': report.realizedCents, 'Basis recognized': report.recognizedBasisCents,
    'Remaining basis': report.remainingBasisCents,
  }).map(([label, value]) => {
    const card = node('article');
    card.append(node('span', label), node('strong', money(value)));
    return card;
  }));
  sales.replaceChildren(...report.sales.map(({ id, asset, realizedCents }) =>
    new Option(id + ' · ' + asset + ' · ' + money(realizedCents), id)));
  sales.disabled = report.sales.length === 0;
  if (sales.disabled) sales.append(new Option('No sales', ''));
  showSale();
  get('open').replaceChildren(...(report.openLots.length
    ? report.openLots.map((lot) => row([lot.asset + ' · ' + lot.id, digits.format(lot.quantity), money(lot.basisCents)]))
    : [row(['No open lots', '—', '—'])]));
  get('adjustments').replaceChildren(...(report.corrections.length
    ? report.corrections.map((event) => node('li', event.id + ' · ' + (event.kind === 'void'
      ? 'Voided ' + event.target
      : 'Corrected ' + event.target + ' to ' + event.quantity + ' units at ' + money(event.priceCents) + ', fee ' + money(event.feeCents))))
    : [node('li', 'No adjustments in this ledger.')]));
  get('report').hidden = false;
  const reconciled = report.acquiredBasisCents === report.recognizedBasisCents + report.remainingBasisCents;
  status.dataset.error = String(!reconciled);
  status.textContent = reconciled ? 'Reconciled. Recognized and remaining basis equal all acquisition costs.' : 'Acquisition costs do not reconcile.';
}

async function load(useExample) {
  loadButton.disabled = replay.disabled = true;
  status.dataset.error = 'false';
  status.textContent = 'Replaying the ledger…';
  try {
    if (useExample) {
      const version = encodeURIComponent(get('version').value);
      get('ledger').value = JSON.stringify(await request('/api/example?version=' + version), null, 2);
    }
    render(await request('/api/replay', { method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: get('ledger').value }));
  } catch (error) {
    status.dataset.error = 'true';
    status.textContent = error.message + (active ? ' Showing the last successful replay.' : '');
  } finally {
    loadButton.disabled = replay.disabled = false;
  }
}

sample.addEventListener('submit', (event) => { event.preventDefault(); load(true); });
replay.addEventListener('click', () => load(false));
sales.addEventListener('change', showSale);
load(true);
