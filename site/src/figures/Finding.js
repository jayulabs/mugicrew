import critique from '@site/recording-kit/capture/critique.txt';

// The reference run's Critique, as the kit captured it: its title is the one-line finding.
export default function Finding() {
  return <>{critique.split('\n')[0].trim()}</>;
}
