using GitReview.Host;
using Xunit;

public class RefreshGateTests
{
    [Fact] public void FinalPrimaryCoversEarlierMutationSignals()
    {
        var gate = new RefreshGate();
        gate.MutationChanged(true);
        for(var i=0;i<4;i++) { gate.Request(); Assert.False(gate.TryStart()); }
        gate.PrimaryStarting(); gate.MutationChanged(false);
        Assert.False(gate.TryStart());
    }
    [Fact] public void LaterChangesGetOneFollowupWithoutParallelReads()
    {
        var gate = new RefreshGate();
        gate.MutationChanged(true); gate.PrimaryStarting();
        for(var i=0;i<4;i++) gate.Request();
        Assert.False(gate.TryStart());
        gate.MutationChanged(false);
        Assert.True(gate.TryStart()); Assert.False(gate.TryStart());
        gate.Finished(); Assert.False(gate.TryStart());
    }
    // A menu entry that opens the panel asks for a read while the panel's own first
    // one is in flight. It has to wait for the answer, not for its request to be queued.
    [Fact] public async Task IdleWaitsForTheReadInFlightAndTheOneQueuedBehindIt()
    {
        var gate = new RefreshGate();
        Assert.True(gate.Idle.IsCompleted);
        gate.Request(); Assert.True(gate.TryStart());
        gate.Request(); Assert.False(gate.TryStart());
        var idle = gate.Idle;
        Assert.False(idle.IsCompleted);
        gate.Finished(); Assert.False(idle.IsCompleted);
        Assert.True(gate.TryStart()); gate.Finished();
        await idle.WaitAsync(TimeSpan.FromSeconds(5));
        Assert.True(gate.Idle.IsCompleted);
    }
    [Fact] public async Task IdleDoesNotWaitForAReadHeldBackByAMutation()
    {
        var gate = new RefreshGate();
        gate.Request(); Assert.True(gate.TryStart());
        var idle = gate.Idle;
        gate.Request(); gate.MutationChanged(true); gate.Finished();
        await idle.WaitAsync(TimeSpan.FromSeconds(5));
    }
    [Fact] public void NoPrimaryAndQueuedOrInflightReadsKeepTheirSignals()
    {
        var gate = new RefreshGate();
        gate.Request(); gate.MutationChanged(true); Assert.False(gate.TryStart());
        gate.MutationChanged(false); Assert.True(gate.TryStart());
        gate.Request(); gate.MutationChanged(true); gate.Finished(); Assert.False(gate.TryStart());
        gate.MutationChanged(false); Assert.True(gate.TryStart());
        gate.Request(); Assert.False(gate.TryStart());
        gate.Finished(); Assert.True(gate.TryStart());
    }
}
