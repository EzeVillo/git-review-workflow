namespace GitReview.Host;

/// <summary>Coalesces observations around mutations without caching CLI state.</summary>
public sealed class RefreshGate
{
    private readonly object _gate = new();
    private bool _busy, _pending, _reading;
    private TaskCompletionSource<bool>? _idle;

    /// <summary>
    /// Completes when no read is in flight and none is about to follow it. Whoever
    /// needs the answer waits here: a request made during a read is only queued.
    /// A read held back by a mutation does not count, because that one can take long.
    /// </summary>
    public Task Idle { get { lock (_gate) return _idle?.Task ?? Task.CompletedTask; } }

    public void Request() { lock (_gate) _pending = true; }
    public void MutationChanged(bool busy) { lock (_gate) _busy = busy; }
    public void PrimaryStarting() { lock (_gate) _pending = false; }
    public bool TryStart()
    {
        lock (_gate)
        {
            if (_busy || _reading || !_pending) return false;
            _pending = false;
            _reading = true;
            _idle ??= new TaskCompletionSource<bool>(TaskCreationOptions.RunContinuationsAsynchronously);
            return true;
        }
    }
    public void Finished()
    {
        lock (_gate)
        {
            _reading = false;
            if (_pending && !_busy) return;
            _idle?.TrySetResult(true);
            _idle = null;
        }
    }
}
