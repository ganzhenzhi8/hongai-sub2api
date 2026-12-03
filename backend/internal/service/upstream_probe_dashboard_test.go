//go:build unit

package service
import("context";"testing";"time";"github.com/stretchr/testify/require")
type upstreamProbeStub struct{ChannelMonitorV2Repository; seconds int}
func(r *upstreamProbeStub)GetUpstreamProbeDashboard(_ context.Context,start,end time.Time,seconds int)(*UpstreamProbeDashboard,error){r.seconds=seconds;return &UpstreamProbeDashboard{Start:start,End:end},nil}
func TestUpstreamProbeDashboardRange(t *testing.T){
 r:=&upstreamProbeStub{};s:=NewChannelMonitorV2Service(r);end:=time.Now()
 for _,value:=range []struct{d time.Duration;seconds int}{{90*time.Minute,180},{24*time.Hour,180},{7*24*time.Hour,3600},{30*24*time.Hour,21600}}{_,err:=s.UpstreamProbeDashboard(context.Background(),end.Add(-value.d),end);require.NoError(t,err);require.Equal(t,value.seconds,r.seconds)}
 for _,value:=range [][2]time.Time{{end,end},{end,end.Add(time.Hour)},{end.Add(-31*24*time.Hour),end},{time.Time{},end}}{_,err:=s.UpstreamProbeDashboard(context.Background(),value[0],value[1]);require.ErrorIs(t,err,ErrChannelMonitorV2InvalidRange)}
}
