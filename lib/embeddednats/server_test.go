package embeddednats

import (
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nkeys"
	"github.com/stretchr/testify/require"
)

func TestOnlyThisProcess(t *testing.T) {
	pair, err := nkeys.CreateUser()
	require.NoError(t, err)
	seed, err := pair.Seed()
	require.NoError(t, err)
	signature, err := NewClientSigHandler(seed)
	require.NoError(t, err)
	server := NewEmbeddedServer(signature.PubKey())
	server.Run()
	defer server.Shutdown()
	require.True(t, server.WaitReady(10*time.Second))
	require.Nil(t, server.ns.Addr(), "it listens to the network")

	options := nats.Options{InProcessServer: server, Nkey: signature.PubKey(), SignatureCB: signature.Sign}
	client, err := options.Connect()
	require.NoError(t, err)
	defer client.Close()
	received, err := client.SubscribeSync("ring")
	require.NoError(t, err)
	require.NoError(t, client.Publish("ring", []byte("one")))
	message, err := received.NextMsg(10 * time.Second)
	require.NoError(t, err)
	require.Equal(t, "one", string(message.Data))
}
