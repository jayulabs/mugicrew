import test from 'node:test';
import assert from 'node:assert/strict';
import { clampStep, prevStep, nextStep, canPrev, canNext, stepCount, stepForKey } from './stepper-state.mjs';

test('Prev and Next stop at the bounds', () => {
  assert.equal(prevStep(0, 3), 0);
  assert.equal(prevStep(2, 3), 1);
  assert.equal(nextStep(2, 3), 2);
  assert.equal(nextStep(0, 3), 1);
  assert.equal(canPrev(0), false);
  assert.equal(canPrev(1), true);
  assert.equal(canNext(2, 3), false);
  assert.equal(canNext(1, 3), true);
});

test('a labelled jump lands on its step and is clamped into range', () => {
  assert.equal(clampStep(1, 3), 1);
  assert.equal(clampStep(-4, 3), 0);
  assert.equal(clampStep(9, 3), 2);
});

test('the count string reads Step n of N', () => {
  assert.equal(stepCount(0, 3), 'Step 1 of 3');
  assert.equal(stepCount(2, 3), 'Step 3 of 3');
});

test('arrow keys step, other keys do not', () => {
  assert.equal(stepForKey('ArrowRight', 0, 3), 1);
  assert.equal(stepForKey('ArrowLeft', 0, 3), 0);
  assert.equal(stepForKey('ArrowLeft', 2, 3), 1);
  assert.equal(stepForKey('a', 1, 3), null);
});
