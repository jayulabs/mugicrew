// The one responder every HITL session step of the reference run uses (triage, the Survey, the
// Grilling and any follow-up Grilling, the Prototype, the approvals). A real crewmate chooses how it
// asks, round after round: through Claude Code's multi-tab question form, or as plain text with an
// empty input box. The kit never knows which in advance, so until the step's bead is done (or the
// session is gone after auto-exit, or its turn ends on the session-finished banner) it waits for the crewmate's turn to end and answers whatever is
// pending, in any mix and order, up to a round cap:
//   - a question form: the recommended option on each tab, then Submit (the io's answerForm);
//   - a plain-text turn: the step's `reply` the first time, the FALLBACK line on every later one
//     (a step with no reply of its own uses FALLBACK from the start).
import { questionForm, crewmateTurn, sessionFinished, turnRunning, inputEmpty } from './screen.mjs';

export const FALLBACK = 'Take your recommended option for the rest.';

// The shape of a screen, for a failure message: what the crewmate was last showing.
export function screenShape(raw) {
  if (!raw) return 'no screen';
  const f = questionForm(raw);
  if (f) return `a question form (${f.options.length} options)`;
  if (turnRunning(raw)) return 'a turn still running';
  if (crewmateTurn(raw)) return 'a finished turn at an empty input';
  return inputEmpty(raw) ? 'an empty input with no finished turn' : 'text typed in the input';
}

// io: {
//   session, bead     names for the failure message (the session is named by its bead id)
//   reply             the step's opening reply, or undefined
//   maxRounds         the round cap
//   done()            the bead state the step waits for holds
//   waitTurn(last)    resolves with the next screen (raw) where the crewmate's turn has ended since
//                     `last` (the first one when last is undefined), or 'gone' once the session ended
//   send(text)        types text and Enter into the session
//   answerForm()      answers the pending form; resolves with the screen after, no form up
// }
// Returns the rounds answered.
export async function respond(io) {
  let last;
  let round = 0;
  let replied = false;
  let shape = 'no screen';
  for (;;) {
    const screen = await io.waitTurn(last);
    if (screen === 'gone' || io.done()) return round;
    if (sessionFinished(screen)) return round; // finished: it waits for the /exit, which no reply here can bring
    shape = screenShape(screen);
    if (round >= io.maxRounds) break;
    if (questionForm(screen)) last = await io.answerForm();
    else if (crewmateTurn(screen)) {
      io.send(!replied && io.reply ? io.reply : FALLBACK);
      replied = true;
      last = screen;
    } else throw new Error(`session ${io.session} (bead ${io.bead}): the crewmate's turn ended on neither a question form nor a finished turn, after ${round} rounds; the last screen was ${shape}`);
    round++;
  }
  throw new Error(`session ${io.session} (bead ${io.bead}) is still not done after ${round} rounds (cap ${io.maxRounds}); the last screen was ${shape}`);
}
