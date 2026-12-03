package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/rolling"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
)

// Exercise the real server shutdown function, real SSE and hijacked WebSocket,
// and the real queued usage worker, without a production database or upstream.
func TestRollingDrainKeepsHTTPWebSocketAndQueuedUsageUntilComplete(t *testing.T) {
	dir,err:=os.MkdirTemp("","rolling-drain-");require.NoError(t,err)
	t.Cleanup(func(){os.RemoveAll(dir)})
	for k,v:=range map[string]string{
		"HONGAI_ROLLING_MODE":"1","HONGAI_ROLLING_INSTANCE":"green",
		"HONGAI_ROLLING_ACTIVATION_FILE":filepath.Join(dir,"proof.json"),
		"HONGAI_ROLLING_CONTROL_SOCKET":filepath.Join(dir,"status.sock"),
		"HONGAI_ROLLING_MAX_OPEN":"20","HONGAI_ROLLING_PEER_MAX_OPEN":"150","HONGAI_ROLLING_OTHER_CONNECTIONS":"20",
	} {t.Setenv(k,v)}
	require.NoError(t,rolling.Configure())
	t.Cleanup(func(){t.Setenv("HONGAI_ROLLING_MODE","0");require.NoError(t,rolling.Configure())})
	pool:=service.NewUsageRecordWorkerPoolWithOptions(service.UsageRecordWorkerPoolOptions{WorkerCount:1,QueueSize:8,TaskTimeout:3*time.Second})
	defer pool.Stop()
	httpRelease,wsRelease,usageRelease:=make(chan struct{}),make(chan struct{}),make(chan struct{})
	defer func(){select{case <-usageRelease:default:close(usageRelease)}}()
	defer func(){select{case <-wsRelease:default:close(wsRelease)}}()
	defer func(){select{case <-httpRelease:default:close(httpRelease)}}()
	var records atomic.Int64
	settle:=func(){pool.Submit(func(context.Context){<-usageRelease;records.Add(1)})}
	mux:=http.NewServeMux()
	mux.HandleFunc("/sse",func(w http.ResponseWriter,r *http.Request){
		w.Header().Set("Content-Type","text/event-stream")
		io.WriteString(w,"data: started\n\n");w.(http.Flusher).Flush()
		<-httpRelease;io.WriteString(w,"data: done\n\n");settle()
	})
	upgrader:=websocket.Upgrader{}
	mux.HandleFunc("/ws",func(w http.ResponseWriter,r *http.Request){
		conn,err:=upgrader.Upgrade(w,r,nil);if err!=nil{return};defer conn.Close()
		conn.WriteMessage(websocket.TextMessage,[]byte("started"))
		<-wsRelease;conn.WriteMessage(websocket.TextMessage,[]byte("done"));settle()
	})
	l,err:=net.Listen("tcp","127.0.0.1:0");require.NoError(t,err)
	server:=&http.Server{Handler:rolling.TrackHTTP(mux)}
	defer server.Close()
	go server.Serve(l)
	url:="http://"+l.Addr().String()
	client:=&http.Client{Timeout:15*time.Second};defer client.CloseIdleConnections()
	resp,err:=client.Get(url+"/sse");require.NoError(t,err);defer resp.Body.Close()
	ws,_,err:=websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(url,"http")+"/ws",nil);require.NoError(t,err);defer ws.Close()
	_,msg,err:=ws.ReadMessage();require.NoError(t,err);require.Equal(t,"started",string(msg))
	done:=make(chan error,1);go func(){done<-shutdownHTTPAndDrain(server)}()
	// Deliberately exceed the old five-second shutdown timeout.
	select{case <-done:t.Fatal("shutdown did not wait for active HTTP");case <-time.After(5100*time.Millisecond):}
	close(httpRelease)
	body,err:=io.ReadAll(resp.Body);require.NoError(t,err);require.Contains(t,string(body),"data: done")
	select{case <-done:t.Fatal("shutdown did not wait for hijacked WebSocket");case <-time.After(30*time.Millisecond):}
	close(wsRelease)
	_,msg,err=ws.ReadMessage();require.NoError(t,err);require.Equal(t,"done",string(msg))
	select{case err:=<-done:require.NoError(t,err);case <-time.After(2*time.Second):t.Fatal("request drain failed")}
	stopped:=make(chan struct{});go func(){pool.Stop();close(stopped)}()
	select{case <-stopped:t.Fatal("usage queue discarded unfinished settlement");case <-time.After(30*time.Millisecond):}
	close(usageRelease)
	select{case <-stopped:case <-time.After(2*time.Second):t.Fatal("usage queue failed to drain")}
	require.EqualValues(t,2,records.Load())
	require.EqualValues(t,0,pool.Stats().DroppedTasks)
}
