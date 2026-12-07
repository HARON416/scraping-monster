import { strict as assert } from 'node:assert';
import { test } from 'node:test';
import { PAGE_SIZE, pageCount, pageNumbers } from '../src/pagination.ts';

test('pages hold at most 50 results', () => {
  assert.equal(PAGE_SIZE, 50);
  assert.deepEqual([0, 1, 50, 51, 100, 101].map(pageCount), [1, 1, 1, 2, 2, 3]);
});

test('page numbers include nearby pages and gaps', () => {
  assert.deepEqual(pageNumbers(1, 1), [1]);
  assert.deepEqual(pageNumbers(1, 10), [1, 2, 'ellipsis', 10]);
  assert.deepEqual(pageNumbers(5, 10), [1, 'ellipsis', 4, 5, 6, 'ellipsis', 10]);
  assert.deepEqual(pageNumbers(9, 10), [1, 'ellipsis', 8, 9, 10]);
});
