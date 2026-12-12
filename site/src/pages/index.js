import React from 'react';
import Layout from '@theme/Layout';
import Link from '@docusaurus/Link';
import Recording from '../components/Recording';

const TAGLINE = 'Build software with decisions instead of code.';

const ONE_LINERS = [
  {
    heading: 'Any idea is a Signal.',
    body: 'A passing thought, an error log or a full spec: file it now and triage it when you are ready.',
  },
  {
    heading: 'The fog clears before the build.',
    body: 'The crew interviews you until the goal is clear, then writes the plan down as a Spec.',
  },
  {
    heading: 'Agents build against your decisions.',
    body: 'They plan, build and review. Nothing lands until you approve it.',
  },
  {
    heading: 'Any repository, any language.',
    body: 'New or existing, one repo or nested repos.',
  },
  {
    heading: 'Runs on Claude Code.',
    body: 'The same claude harness you already use.',
  },
];

export default function Home() {
  return (
    <Layout title="mugicrew" description={TAGLINE}>
      <main className="hero-page">
        <div className="container">
          <section className="hero-page__split">
            <div className="hero-page__copy">
              <h1>mugicrew</h1>
              <p id="what-it-is" className="hero-page__lede">{TAGLINE}</p>
              <p>
                mugicrew helps you build in your repository with a well-defined process. File ideas as Signals, and
                mugicrew breaks each one into smaller pieces that can be worked across many sessions. Important
                decisions wait on your judgment, and you can delegate more of them to agents as you gain confidence.
              </p>
              <p>Free and open-source forever.</p>
              <div className="hero-page__cta">
                <Link className="hero-page__btn" to="/learn">Start learning &rarr;</Link>
                <Link className="hero-page__quiet" to="/try/install">or install it now &rarr;</Link>
              </div>
            </div>
            <div className="hero-page__media">
              <Recording
                name="hero-loop"
                label="Recording of the mugicrew TUI moving from the Inbox through a Chart and a Checkpoint to the Graph"
              />
            </div>
          </section>
          <ul className="hero-page__strip">
            {ONE_LINERS.map(({ heading, body }) => (
              <li key={heading}>
                <strong>{heading}</strong>
                <span>{body}</span>
              </li>
            ))}
          </ul>
        </div>
      </main>
    </Layout>
  );
}
