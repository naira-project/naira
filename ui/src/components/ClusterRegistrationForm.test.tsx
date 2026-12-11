import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { expect, test, vi } from 'vitest';
import { MAX_KUBECONFIG_BYTES, type Registration } from '../lib/workspacesApi';
import { ClusterRegistrationForm } from './ClusterRegistrationForm';

const registration: Registration = {
  id: 'id',
  workspaceId: 'test-workspace',
  name: 'production',
  kubernetes: { apiEndpoint: 'https://target.example.com' },
  validationStatus: 'READY',
};

test('submits pasted credentials and clears the form copy even when the server rejects them', async () => {
  // Given a rejected save, the submitted credentials must not remain in the form.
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
  // When a file is selected, populate the editable text without keeping the file selected.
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
  // Given a saved registration, a name-only edit must not require a kubeconfig or send a replacement.
  const save = vi.fn().mockResolvedValue(true);
  const close = vi.fn();
  render(
    <ClusterRegistrationForm
      registration={registration}
      busy={false}
      onSave={save}
      onCancel={close}
    />,
  );
  expect(screen.getByLabelText('Replacement kubeconfig')).toHaveValue('');
  fireEvent.submit(screen.getByRole('form', { name: 'Cluster registration' }));
  await waitFor(() => expect(save).toHaveBeenCalledWith({ name: 'production' }, 'id'));
  expect(close).toHaveBeenCalled();
});

test.each(['retry replacement', 'keep existing credentials'])(
  'after a failed upload, the user can %s explicitly',
  async (nextAction) => {
    // Given a replacement the server rejects, keep the intent without retaining the credential.
    const save = vi.fn().mockResolvedValueOnce(false).mockResolvedValueOnce(true);
    const close = vi.fn();
    render(
      <ClusterRegistrationForm
        registration={registration}
        busy={false}
        onSave={save}
        onCancel={close}
      />,
    );
    const form = screen.getByRole('form', { name: 'Cluster registration' });
    const kubeconfig = screen.getByLabelText('Replacement kubeconfig');
    const context = screen.getByLabelText('Context (optional)');
    fireEvent.change(screen.getByLabelText('Cluster name'), { target: { value: 'renamed' } });
    fireEvent.change(kubeconfig, { target: { value: 'private-kubeconfig' } });
    fireEvent.change(context, { target: { value: 'reader' } });
    fireEvent.submit(form);

    expect(await screen.findByRole('alert')).toHaveTextContent('replacement kubeconfig again');
    expect(kubeconfig).toHaveValue('');
    expect(kubeconfig).toBeRequired();
    expect(context).toHaveValue('');
    expect(close).not.toHaveBeenCalled();

    // When the user submits again without credentials, do not silently downgrade to a rename.
    fireEvent.submit(form);
    expect(save).toHaveBeenCalledTimes(1);

    // Then a retry or a metadata-only edit requires an explicit user choice.
    if (nextAction === 'retry replacement') {
      fireEvent.change(kubeconfig, { target: { value: 'new-kubeconfig' } });
      fireEvent.change(context, { target: { value: 'new-context' } });
      fireEvent.submit(form);
      expect(save).toHaveBeenLastCalledWith(
        { name: 'renamed', kubeconfig: 'new-kubeconfig', kubernetes: { context: 'new-context' } },
        registration.id,
      );
    } else {
      fireEvent.click(screen.getByRole('button', { name: 'Keep existing credentials' }));
      expect(kubeconfig).not.toBeRequired();
      fireEvent.submit(form);
      expect(save).toHaveBeenLastCalledWith({ name: 'renamed' }, registration.id);
    }
    await waitFor(() => expect(close).toHaveBeenCalledOnce());
  },
);
