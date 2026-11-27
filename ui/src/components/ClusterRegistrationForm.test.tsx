import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { expect, test, vi } from 'vitest';
import { MAX_KUBECONFIG_BYTES } from '../lib/workspacesApi';
import { ClusterRegistrationForm } from './ClusterRegistrationForm';

test('submits pasted credentials and clears the form copy even when the server rejects them', async () => {
  const save = vi.fn().mockResolvedValue(false);
  render(<ClusterRegistrationForm busy={false} onSave={save} onCancel={vi.fn()} />);
  fireEvent.change(screen.getByLabelText('Cluster name'), { target: { value: 'production' } });
  fireEvent.change(screen.getByLabelText('Kubeconfig'), {
    target: { value: 'private-kubeconfig' },
  });
  fireEvent.change(screen.getByLabelText('Context (optional)'), { target: { value: 'reader' } });
  fireEvent.submit(screen.getByRole('form', { name: 'Cluster registration' }));
  await waitFor(() =>
    expect(save).toHaveBeenCalledWith(
      { name: 'production', kubeconfig: 'private-kubeconfig', kubernetes: { context: 'reader' } },
      undefined,
    ),
  );
  expect(screen.getByLabelText('Kubeconfig')).toHaveValue('');
  expect(screen.getByLabelText('Context (optional)')).toHaveValue('');
});

test('reads uploaded files without retaining the file selection', async () => {
  render(<ClusterRegistrationForm busy={false} onSave={vi.fn()} onCancel={vi.fn()} />);
  const file = new File(['private-file-config'], 'reader.kubeconfig');
  Object.defineProperty(file, 'text', { value: async () => 'private-file-config' });
  fireEvent.change(screen.getByLabelText('Kubeconfig file'), { target: { files: [file] } });
  await waitFor(() =>
    expect(screen.getByLabelText('Kubeconfig')).toHaveValue('private-file-config'),
  );
  expect(screen.getByLabelText('Kubeconfig file')).toHaveValue('');
});

test('rejects oversized files before reading', async () => {
  render(<ClusterRegistrationForm busy={false} onSave={vi.fn()} onCancel={vi.fn()} />);
  const file = new File(['small'], 'large.kubeconfig');
  Object.defineProperty(file, 'size', { value: MAX_KUBECONFIG_BYTES + 1 });
  const read = vi.fn();
  Object.defineProperty(file, 'text', { value: read });
  fireEvent.change(screen.getByLabelText('Kubeconfig file'), { target: { files: [file] } });
  expect(await screen.findByRole('alert')).toHaveTextContent('512 KiB');
  expect(read).not.toHaveBeenCalled();
});

test('editing does not request or submit existing credentials', async () => {
  const save = vi.fn().mockResolvedValue(true);
  const close = vi.fn();
  render(
    <ClusterRegistrationForm
      registration={{
        id: 'id',
        workspaceId: 'test-workspace',
        name: 'production',
        kubernetes: { apiEndpoint: 'https://target.example.com' },
        validationStatus: 'READY',
      }}
      busy={false}
      onSave={save}
      onCancel={close}
    />,
  );
  expect(screen.getByLabelText('Replacement kubeconfig (optional)')).toHaveValue('');
  fireEvent.submit(screen.getByRole('form', { name: 'Cluster registration' }));
  await waitFor(() => expect(save).toHaveBeenCalledWith({ name: 'production' }, 'id'));
  expect(close).toHaveBeenCalled();
});
