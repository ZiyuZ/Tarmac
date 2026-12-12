type Cell = number | string | undefined;

export function csvRow(cells: Cell[]) {
  return cells
    .map((value) => {
      if (value === undefined) return '';
      if (typeof value === 'number') return String(value);
      // Spreadsheet applications may interpret names and metric keys as formulas.
      const safe = /^\s*[=+@-]|^[\t\r\n]/.test(value) ? "'" + value : value;
      return '"' + safe.replaceAll('"', '""') + '"';
    })
    .join(',');
}

export function exportCsv(name: string, rows: Cell[][]) {
  const file = new Blob(['\uFEFF', rows.map(csvRow).join('\r\n')], {
    type: 'text/csv;charset=utf-8',
  });
  const url = URL.createObjectURL(file);
  const link = document.createElement('a');
  link.href = url;
  link.download = name + '.csv';
  link.click();
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}
