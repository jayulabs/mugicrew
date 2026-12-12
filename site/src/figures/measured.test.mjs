import test from 'node:test';
import assert from 'node:assert/strict';
import { readFigure } from './measured.mjs';

const figures = { mugicrewVersion: '0.9.1', goVersion: '1.24.2', planUsage: '4' };

test('a named measured figure is read from the figures file', () => {
  assert.equal(readFigure(figures, 'mugicrewVersion'), '0.9.1');
  assert.equal(readFigure(figures, 'planUsage'), '4');
});

test('an unknown name fails the build, naming the known ones', () => {
  assert.throws(() => readFigure(figures, 'elapsed'), /unknown measured figure "elapsed".*goVersion/);
  assert.throws(() => readFigure(figures, undefined), /unknown measured figure/);
});
