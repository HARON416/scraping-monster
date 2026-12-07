import { strict as assert } from 'node:assert';
import { test } from 'node:test';
import { buildLocationQueries } from '../src/searchQueries.ts';

test('builds one query for every keyword and location', () => {
  assert.deepEqual(buildLocationQueries('salons, bars', 'Toronto, Vancouver', 'Canada'), [
    'salons in Toronto, Canada', 'salons in Vancouver, Canada',
    'bars in Toronto, Canada', 'bars in Vancouver, Canada',
  ]);
});

test('trims terms, ignores empty entries, and requires all parts', () => {
  assert.deepEqual(buildLocationQueries('  salons, ,', ' Vancouver , ', ' Canada '), ['salons in Vancouver, Canada']);
  assert.deepEqual(buildLocationQueries(' , ', 'Vancouver', 'Canada'), []);
  assert.deepEqual(buildLocationQueries('salons', ', ', 'Canada'), []);
  assert.deepEqual(buildLocationQueries('salons', 'Vancouver', ' '), []);
});

test('supports one or many terms on either side', () => {
  assert.deepEqual(buildLocationQueries('salons', 'Toronto', 'Canada'), ['salons in Toronto, Canada']);
  assert.deepEqual(buildLocationQueries('salons, bars', 'Toronto', 'Canada'), ['salons in Toronto, Canada', 'bars in Toronto, Canada']);
  assert.deepEqual(buildLocationQueries('salons', 'Toronto, Vancouver', 'Canada'), ['salons in Toronto, Canada', 'salons in Vancouver, Canada']);
  const queries = buildLocationQueries('salons, bars, dealerships', 'Toronto, Vancouver, British Columbia', 'Canada');
  assert.equal(queries.length, 9);
  assert.equal(queries[8], 'dealerships in British Columbia, Canada');
});
