// Package fabric implements the ledger interface on Hyperledger Fabric via the
// Fabric Gateway client. Each PaperSeal user submits with their own X.509
// identity (enrolled with role/pid attributes) so the chaincode sees the real
// caller.
package fabric

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/hyperledger/fabric-gateway/pkg/client"
	"github.com/hyperledger/fabric-gateway/pkg/hash"
	"github.com/hyperledger/fabric-gateway/pkg/identity"
	"github.com/hyperledger/fabric-protos-go-apiv2/gateway"
	"github.com/hyperledger/fabric-protos-go-apiv2/peer"
	"github.com/paperseal/backend/internal/ledger"
	"github.com/paperseal/chaincode/core"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/status"
)

// Connection describes how a user reaches their organisation's peer.
type Connection struct {
	MSPID            string `json:"mspId"`
	PeerEndpoint     string `json:"peerEndpoint"`
	PeerHostOverride string `json:"peerHostOverride"`
	TLSCACertPath    string `json:"tlsCACertPath"`
}

type userConn struct {
	gw   *client.Gateway
	conn *grpc.ClientConn
	cc   *client.Contract
}

// Ledger is the Fabric-backed ledger.
type Ledger struct {
	idDir, channel, chaincode string
	mu                        sync.Mutex
	users                     map[string]*userConn
}

var _ ledger.Ledger = (*Ledger)(nil)

// New creates a Fabric ledger; connections are opened lazily per user.
func New(idDir, channel, chaincode string) (*Ledger, error) {
	if st, err := os.Stat(idDir); err != nil || !st.IsDir() {
		return nil, fmt.Errorf("identity directory %s not found; run `make fabric-enroll`", idDir)
	}
	return &Ledger{idDir: idDir, channel: channel, chaincode: chaincode, users: map[string]*userConn{}}, nil
}

func (l *Ledger) Mode() string                  { return "fabric" }
func (l *Ledger) Now(context.Context) time.Time { return time.Now().UTC() }

// Close closes every gateway connection.
func (l *Ledger) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, u := range l.users {
		u.gw.Close()
		u.conn.Close()
	}
	l.users = map[string]*userConn{}
	return nil
}

func (l *Ledger) contract(userID string) (*client.Contract, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if u, ok := l.users[userID]; ok {
		return u.cc, nil
	}
	dir := filepath.Join(l.idDir, userID)
	var cfg Connection
	b, err := os.ReadFile(filepath.Join(dir, "connection.json"))
	if err != nil {
		return nil, fmt.Errorf("no Fabric identity for %s: %w", userID, err)
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		return nil, err
	}
	certPEM, err := os.ReadFile(filepath.Join(dir, "cert.pem"))
	if err != nil {
		return nil, err
	}
	cert, err := identity.CertificateFromPEM(certPEM)
	if err != nil {
		return nil, err
	}
	id, err := identity.NewX509Identity(cfg.MSPID, cert)
	if err != nil {
		return nil, err
	}
	keyPEM, err := os.ReadFile(filepath.Join(dir, "key.pem"))
	if err != nil {
		return nil, err
	}
	pk, err := identity.PrivateKeyFromPEM(keyPEM)
	if err != nil {
		return nil, err
	}
	sign, err := identity.NewPrivateKeySign(pk)
	if err != nil {
		return nil, err
	}
	caPEM, err := os.ReadFile(cfg.TLSCACertPath)
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		return nil, errors.New("bad TLS CA certificate")
	}
	conn, err := grpc.NewClient(cfg.PeerEndpoint, grpc.WithTransportCredentials(credentials.NewClientTLSFromCert(pool, cfg.PeerHostOverride)))
	if err != nil {
		return nil, err
	}
	gw, err := client.Connect(id, client.WithSign(sign), client.WithHash(hash.SHA256), client.WithClientConnection(conn),
		client.WithEvaluateTimeout(10*time.Second), client.WithEndorseTimeout(30*time.Second),
		client.WithSubmitTimeout(10*time.Second), client.WithCommitStatusTimeout(time.Minute))
	if err != nil {
		conn.Close()
		return nil, err
	}
	cc := gw.GetNetwork(l.channel).GetContract(l.chaincode)
	l.users[userID] = &userConn{gw: gw, conn: conn, cc: cc}
	return cc, nil
}

// withDetails appends gateway error details (which carry the chaincode's
// "PSERR|CODE|msg") to the error text so ledger.ParseError can find them.
func withDetails(err error) error {
	var msgs []string
	for _, d := range status.Convert(err).Details() {
		if ed, ok := d.(*gateway.ErrorDetail); ok {
			msgs = append(msgs, ed.GetMessage())
		}
	}
	if len(msgs) == 0 {
		return err
	}
	return fmt.Errorf("%w: %s", err, strings.Join(msgs, "; "))
}

// call evaluates or submits a transaction and decodes the JSON result.
func call[T any](ctx context.Context, l *Ledger, c ledger.Caller, submit bool, fn string, transient map[string][]byte, args ...string) (T, string, error) {
	var zero T
	cc, err := l.contract(c.UserID)
	if err != nil {
		return zero, "", err
	}
	var out []byte
	var txID string
	if !submit {
		out, err = cc.EvaluateWithContext(ctx, fn, client.WithArguments(args...))
		if err != nil {
			return zero, "", withDetails(err)
		}
	} else {
		for attempt := 0; ; attempt++ {
			opts := []client.ProposalOption{client.WithArguments(args...)}
			if transient != nil {
				opts = append(opts, client.WithTransient(transient))
			}
			prop, err := cc.NewProposal(fn, opts...)
			if err != nil {
				return zero, "", err
			}
			tx, err := prop.EndorseWithContext(ctx)
			if err != nil {
				return zero, "", withDetails(err)
			}
			commit, err := tx.SubmitWithContext(ctx)
			if err != nil {
				return zero, "", withDetails(err)
			}
			st, err := commit.StatusWithContext(ctx)
			if err != nil {
				return zero, "", withDetails(err)
			}
			if st.Code == peer.TxValidationCode_MVCC_READ_CONFLICT && attempt < 3 {
				continue // concurrent update (e.g. two releases); re-endorse
			}
			if !st.Successful {
				return zero, "", fmt.Errorf("transaction %s failed to commit: %s", st.TransactionID, st.Code)
			}
			out, txID = tx.Result(), st.TransactionID
			break
		}
	}
	if len(out) == 0 {
		return zero, txID, nil
	}
	var v T
	if err := json.Unmarshal(out, &v); err != nil {
		return zero, txID, fmt.Errorf("decode %s result: %w", fn, err)
	}
	return v, txID, nil
}

func mustJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

func (l *Ledger) CreateExam(ctx context.Context, c ledger.Caller, in core.CreateExamInput) (*core.Exam, string, error) {
	return call[*core.Exam](ctx, l, c, true, core.FnCreateExam, nil, mustJSON(in))
}

func (l *Ledger) SealExam(ctx context.Context, c ledger.Caller, in core.SealExamInput) (*core.Exam, string, error) {
	return call[*core.Exam](ctx, l, c, true, core.FnSealExam, nil, mustJSON(in))
}

func (l *Ledger) ReleaseShare(ctx context.Context, c ledger.Caller, examID, custodianID, share, salt string) (*core.ReleaseResult, error) {
	v, _, err := call[*core.ReleaseResult](ctx, l, c, true, core.FnReleaseShare,
		map[string][]byte{"share": []byte(share), "salt": []byte(salt)}, examID, custodianID)
	return v, err
}

func (l *Ledger) Handover(ctx context.Context, c ledger.Caller, in core.HandoverInput) (*core.CustodyEvent, error) {
	v, _, err := call[*core.CustodyEvent](ctx, l, c, true, core.FnHandover, nil, mustJSON(in))
	return v, err
}

func (l *Ledger) LogPaperAccess(ctx context.Context, c ledger.Caller, examID string) (*core.AccessRecord, error) {
	v, _, err := call[*core.AccessRecord](ctx, l, c, true, core.FnLogPaperAccess, nil, examID)
	return v, err
}

func (l *Ledger) RecordLeakTrace(ctx context.Context, c ledger.Caller, in core.LeakTraceInput) (*core.LeakTrace, error) {
	v, _, err := call[*core.LeakTrace](ctx, l, c, true, core.FnRecordLeakTrace, nil, mustJSON(in))
	return v, err
}

func eval[T any](ctx context.Context, l *Ledger, c ledger.Caller, fn string, args ...string) (T, error) {
	v, _, err := call[T](ctx, l, c, false, fn, nil, args...)
	return v, err
}

func (l *Ledger) GetExam(ctx context.Context, c ledger.Caller, id string) (*core.Exam, error) {
	return eval[*core.Exam](ctx, l, c, core.FnGetExam, id)
}
func (l *Ledger) ListExams(ctx context.Context, c ledger.Caller) ([]core.Exam, error) {
	return eval[[]core.Exam](ctx, l, c, core.FnListExams)
}
func (l *Ledger) GetShareCommitments(ctx context.Context, c ledger.Caller, id string) ([]core.ShareCommitment, error) {
	return eval[[]core.ShareCommitment](ctx, l, c, core.FnGetShareCommitments, id)
}
func (l *Ledger) GetReleasedShares(ctx context.Context, c ledger.Caller, id string) ([]core.ShareRelease, error) {
	return eval[[]core.ShareRelease](ctx, l, c, core.FnGetReleasedShares, id)
}
func (l *Ledger) GetVariantCommitments(ctx context.Context, c ledger.Caller, id string) ([]core.VariantCommitment, error) {
	return eval[[]core.VariantCommitment](ctx, l, c, core.FnGetVariantCommitments, id)
}
func (l *Ledger) FindVariantByFingerprint(ctx context.Context, c ledger.Caller, id, fp string) (*core.VariantCommitment, error) {
	return eval[*core.VariantCommitment](ctx, l, c, core.FnFindVariantByFingerprint, id, fp)
}
func (l *Ledger) GetCustodyLog(ctx context.Context, c ledger.Caller, id, centre string) (*core.CustodyLog, error) {
	return eval[*core.CustodyLog](ctx, l, c, core.FnGetCustodyLog, id, centre)
}
func (l *Ledger) GetReleaseAttempts(ctx context.Context, c ledger.Caller, id string) ([]core.ReleaseAttempt, error) {
	return eval[[]core.ReleaseAttempt](ctx, l, c, core.FnGetReleaseAttempts, id)
}
func (l *Ledger) GetAuditTrail(ctx context.Context, c ledger.Caller, id string) ([]core.AuditEvent, error) {
	return eval[[]core.AuditEvent](ctx, l, c, core.FnGetAuditTrail, id)
}
func (l *Ledger) GetLeakTraces(ctx context.Context, c ledger.Caller, id string) ([]core.LeakTrace, error) {
	return eval[[]core.LeakTrace](ctx, l, c, core.FnGetLeakTraces, id)
}
func (l *Ledger) GetExamHistory(ctx context.Context, c ledger.Caller, id string) ([]core.HistoryEntry, error) {
	return eval[[]core.HistoryEntry](ctx, l, c, core.FnGetExamHistory, id)
}
