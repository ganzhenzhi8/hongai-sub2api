package rolling

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCoordinatedUpdateStagesWithoutReplacingExecutable(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "deploy-")
	require.NoError(t, err)
	t.Cleanup(func(){os.RemoveAll(dir)})
	previous := current
	current = New(Config{Enabled:true, Instance:"test-new"})
	t.Cleanup(func(){current=previous})
	t.Setenv("HONGAI_ROLLING_UPDATE_DIR", dir)
	t.Setenv("HONGAI_ROLLING_DEPLOY_SOCKET", filepath.Join(dir,"publisher.sock"))
	listener, err := net.Listen("unix", filepath.Join(dir,"publisher.sock"))
	require.NoError(t,err)
	var received pendingRelease
	mux := http.NewServeMux()
	mux.HandleFunc("/prepare",func(w http.ResponseWriter,r *http.Request){ w.WriteHeader(200) })
	mux.HandleFunc("/restart",func(w http.ResponseWriter,r *http.Request){
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {w.WriteHeader(400);return}; w.WriteHeader(202)
	})
	server := &http.Server{Handler:mux}
	go server.Serve(listener)
	t.Cleanup(func(){server.Close()})
	exe := filepath.Join(dir,"running")
	newBinary := filepath.Join(dir,"download")
	require.NoError(t,os.WriteFile(exe,[]byte("old executable"),0755))
	require.NoError(t,os.WriteFile(newBinary,[]byte("new verified executable"),0755))
	require.NoError(t,StageRelease(context.Background(),newBinary))
	stillOld, err := os.ReadFile(exe)
	require.NoError(t,err)
	require.Equal(t,"old executable",string(stillOld))
	staged, err := os.ReadFile(filepath.Join(dir,"pending.binary"))
	require.NoError(t,err)
	require.Equal(t,"new verified executable",string(staged))
	require.NoError(t,RequestDeployment(context.Background()))
	require.Equal(t,"test-new",received.Instance)
	require.Len(t,received.SHA256,64)
	require.NoError(t,os.WriteFile(filepath.Join(dir,"pending.json"),[]byte(`{"instance":"wrong","sha256":"bad"}`),0600))
	require.Error(t,RequestDeployment(context.Background()))
}

func TestCoordinatedUpdateUnavailableDoesNotStage(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp","deploy-")
	require.NoError(t,err)
	t.Cleanup(func(){os.RemoveAll(dir)})
	previous := current
	current = New(Config{Enabled:true,Instance:"test"})
	t.Cleanup(func(){current=previous})
	t.Setenv("HONGAI_ROLLING_UPDATE_DIR",dir)
	t.Setenv("HONGAI_ROLLING_DEPLOY_SOCKET",filepath.Join(dir,"missing.sock"))
	source := filepath.Join(dir,"source")
	require.NoError(t,os.WriteFile(source,[]byte("release"),0755))
	require.Error(t,StageRelease(context.Background(),source))
	_, err = os.Stat(filepath.Join(dir,"pending.binary"))
	require.True(t,os.IsNotExist(err))
}
