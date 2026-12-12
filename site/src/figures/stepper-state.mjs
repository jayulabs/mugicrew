// Pure step-state logic for the Stepper (ADR 0491).
export const clampStep = (i, n) => Math.max(0, Math.min(n - 1, i));
export const prevStep = (i, n) => clampStep(i - 1, n);
export const nextStep = (i, n) => clampStep(i + 1, n);
export const canPrev = (i) => i > 0;
export const canNext = (i, n) => i < n - 1;
export const stepCount = (i, n) => `Step ${i + 1} of ${n}`;
// The step an arrow key moves to, or null for any other key.
export function stepForKey(key, i, n) {
  if (key === 'ArrowLeft') return prevStep(i, n);
  if (key === 'ArrowRight') return nextStep(i, n);
  return null;
}
