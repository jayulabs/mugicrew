// Hand-ordered Learn outline: the index, then Tutorial (0–10), Going further (G1–G3) and Reference.
// Pagination follows this order; the Reference pages opt out through their front matter.
const tutorial = [
  ['set-up-to-follow-along', '0. Set up to follow along'],
  ['meet-the-tui', '1. Meet the TUI and file the Signal'],
  ['triage', '2. Triage'],
  ['survey-the-fog', '3. Survey the fog'],
  ['start-the-loop', '4. Start the loop and clear the fog'],
  ['approve-and-land-the-chart', '5. Approve and land the Chart'],
  ['the-spec-and-the-checkpoint', '6. The Spec and the Checkpoint'],
  ['review-and-critiques', '7. Review and Critiques'],
  ['approve-the-checkpoint', '8. Approve the Checkpoint'],
  ['track-your-checkpoint-to-its-land', '9. Track your Checkpoint to its land'],
  ['run-what-you-built', '10. Run what you built'],
];
const goingFurther = [
  ['retrospective-and-discussions', 'G1. Retrospective and Discussions'],
  ['initiatives', 'G2. Initiatives'],
  ['third-party-support', 'G3. Third-party support'],
];
const items = (dir, rows) => rows.map(([id, label]) => ({ type: 'doc', id: `${dir}/${id}`, label }));

module.exports = {
  learn: [
    'index',
    { type: 'category', label: 'Tutorial', collapsible: false, collapsed: false, items: items('tutorial', tutorial) },
    { type: 'category', label: 'Going further', collapsible: false, collapsed: false, items: items('going-further', goingFurther) },
    {
      type: 'category',
      label: 'Reference',
      collapsible: false,
      collapsed: false,
      items: [
        'bead-glossary',
        'cli-verbs',
        'troubleshooting',
        { type: 'doc', id: 'customization/configuration', label: 'Customization' },
        {
          type: 'category',
          label: 'Third-party support',
          collapsible: false,
          collapsed: false,
          items: [
            { type: 'doc', id: 'third-party-support/gitlab', label: 'GitLab' },
            { type: 'doc', id: 'third-party-support/jira', label: 'Jira' },
          ],
        },
      ],
    },
  ],
};
