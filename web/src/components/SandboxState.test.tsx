import { render, screen } from '@testing-library/react';
import { expect, it } from 'vitest';
import type { WorkItem } from '../api/client';
import { SandboxState } from './SandboxState';

it.each([{}, { status: null }, { status: '' }])(
  'shows Unknown with a neutral question-mark icon for sandbox %j',
  (sandbox) => {
    const item: WorkItem = JSON.parse(JSON.stringify({ sandbox }));
    render(<SandboxState item={item} />);

    const badge = screen.getByText('Unknown');
    expect(badge).toHaveClass('status');
    expect(badge.querySelector('svg.lucide-circle-question-mark')).toHaveAttribute(
      'aria-hidden',
      'true',
    );
  },
);

it.each([
  ['preparing', 'Preparing', 'lucide-loader-circle'],
  ['prepared', 'Prepared', 'lucide-check'],
  ['deleting', 'Deleting', 'lucide-loader-circle'],
  ['deleted', 'Deleted', 'lucide-square'],
  ['error', 'Error', 'lucide-circle-alert'],
])('preserves the %s lifecycle badge', (status, label, icon) => {
  const item: WorkItem = JSON.parse(JSON.stringify({ sandbox: { status } }));
  render(<SandboxState item={item} />);

  expect(screen.getByText(label).querySelector(`svg.${icon}`)).toHaveAttribute(
    'aria-hidden',
    'true',
  );
});

it.each([undefined, null])('shows Not requested when the sandbox is %j', (sandbox) => {
  const item: WorkItem = JSON.parse(JSON.stringify({ sandbox }));
  render(<SandboxState item={item} />);

  expect(screen.getByText('Not requested')).toBeInTheDocument();
  expect(screen.queryByText('Unknown')).not.toBeInTheDocument();
});

it('retains public sandbox errors alongside an unknown status', () => {
  const item: WorkItem = JSON.parse(JSON.stringify({ sandbox: { error: 'Status unavailable' } }));
  render(<SandboxState item={item} />);

  expect(screen.getByText('Unknown')).toBeInTheDocument();
  expect(screen.getByRole('status')).toHaveTextContent('Sandbox: Status unavailable');
});
