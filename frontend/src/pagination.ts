export const PAGE_SIZE = 50;

export function pageCount(resultCount: number): number {
  return Math.max(1, Math.ceil(resultCount / PAGE_SIZE));
}

export function pageNumbers(current: number, total: number): (number | 'ellipsis')[] {
  const visible = new Set([1, total, current - 1, current, current + 1]);
  const pages = [...visible].filter(page => page >= 1 && page <= total).sort((a, b) => a - b);
  const result: (number | 'ellipsis')[] = [];
  for (const page of pages) {
    const last = result[result.length - 1];
    if (typeof last === 'number' && page - last === 2) result.push(last + 1);
    else if (typeof last === 'number' && page - last > 2) result.push('ellipsis');
    result.push(page);
  }
  return result;
}
