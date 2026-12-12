import figures from './figures.json';
import { readFigure } from './measured.mjs';

// <Measured name="goVersion" />: a figure measured by the reference run, never hard-coded.
export default function Measured({ name }) {
  return <>{readFigure(figures, name)}</>;
}
