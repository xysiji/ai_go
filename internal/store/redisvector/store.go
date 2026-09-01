// Package redisvector stores document vectors in Redis 8 Vector Sets.
package redisvector

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"ai_go/internal/vectorstore"

	"github.com/redis/go-redis/v9"
)

type Config struct {
	Namespace        string
	IndexVersion     string
	EmbeddingModel   string
	Dimension        int
	ChunkVersion     string
	OperationTimeout time.Duration
	ExactSearch      bool
}

type Store struct {
	client           *redis.Client
	dimension        int
	operationTimeout time.Duration
	exactSearch      bool
	vectorKey        string
	manifestKey      string
	documentPrefix   string
	manifest         map[string]string
}

func New(client *redis.Client, config Config) (*Store, error) {
	if client == nil || strings.TrimSpace(config.Namespace) == "" ||
		strings.TrimSpace(config.IndexVersion) == "" ||
		strings.TrimSpace(config.EmbeddingModel) == "" ||
		config.Dimension <= 0 || strings.TrimSpace(config.ChunkVersion) == "" ||
		config.OperationTimeout <= 0 {
		return nil, vectorstore.ErrInvalidConfig
	}
	manifest := map[string]string{
		"index_version":   config.IndexVersion,
		"embedding_model": config.EmbeddingModel,
		"dimension":       strconv.Itoa(config.Dimension),
		"chunk_version":   config.ChunkVersion,
		"algorithm":       "redis-vector-set-hnsw",
		"distance":        "cosine",
		"storage":         "fp32-noquant",
	}
	fingerprint := manifestFingerprint(manifest)
	base := strings.TrimSuffix(config.Namespace, ":")
	return &Store{
		client:           client,
		dimension:        config.Dimension,
		operationTimeout: config.OperationTimeout,
		exactSearch:      config.ExactSearch,
		vectorKey:        base + ":vectors:" + fingerprint,
		manifestKey:      base + ":index:" + fingerprint + ":manifest",
		documentPrefix:   base + ":document:" + fingerprint + ":",
		manifest:         manifest,
	}, nil
}

func (s *Store) CreateIndex(ctx context.Context) error {
	operationCtx, cancel := context.WithTimeout(ctx, s.operationTimeout)
	defer cancel()

	stored, err := s.client.HGetAll(operationCtx, s.manifestKey).Result()
	if err != nil {
		return fmt.Errorf("read vector index manifest: %w", err)
	}
	if len(stored) == 0 {
		values := make(map[string]any, len(s.manifest))
		for key, value := range s.manifest {
			values[key] = value
		}
		if err := s.client.HSet(operationCtx, s.manifestKey, values).Err(); err != nil {
			return fmt.Errorf("create vector index manifest: %w", err)
		}
	} else if !sameManifest(stored, s.manifest) {
		return vectorstore.ErrManifestConflict
	}

	exists, err := s.client.Exists(operationCtx, s.vectorKey).Result()
	if err != nil {
		return fmt.Errorf("check vector set: %w", err)
	}
	if exists > 0 {
		dimension, err := s.client.VDim(operationCtx, s.vectorKey).Result()
		if err != nil {
			return fmt.Errorf("read vector set dimension: %w", err)
		}
		if dimension != int64(s.dimension) {
			return vectorstore.ErrManifestConflict
		}
	}
	return nil
}

// Check verifies that Redis is reachable and that the configured manifest and
// any existing vector set still match this process.
func (s *Store) Check(ctx context.Context) error {
	operationCtx, cancel := context.WithTimeout(ctx, s.operationTimeout)
	defer cancel()
	stored, err := s.client.HGetAll(operationCtx, s.manifestKey).Result()
	if err != nil {
		return fmt.Errorf("read vector index manifest: %w", err)
	}
	if len(stored) == 0 || !sameManifest(stored, s.manifest) {
		return vectorstore.ErrManifestConflict
	}
	exists, err := s.client.Exists(operationCtx, s.vectorKey).Result()
	if err != nil {
		return fmt.Errorf("check vector set: %w", err)
	}
	if exists == 0 {
		return nil
	}
	dimension, err := s.client.VDim(operationCtx, s.vectorKey).Result()
	if err != nil {
		return fmt.Errorf("read vector set dimension: %w", err)
	}
	if dimension != int64(s.dimension) {
		return vectorstore.ErrManifestConflict
	}
	return nil
}

func (s *Store) UpsertChunks(ctx context.Context, userID uint64, documentID string, records []vectorstore.Record) error {
	if userID == 0 || strings.TrimSpace(documentID) == "" || len(records) == 0 {
		return vectorstore.ErrInvalidRecord
	}
	seen := make(map[string]struct{}, len(records))
	for _, record := range records {
		if record.Metadata.UserID != userID || record.Metadata.DocumentID != documentID || strings.TrimSpace(record.Metadata.ChunkID) == "" ||
			strings.TrimSpace(record.Metadata.Content) == "" || record.Metadata.EndRune < record.Metadata.StartRune {
			return vectorstore.ErrInvalidRecord
		}
		if len(record.Vector) != s.dimension {
			return vectorstore.ErrInvalidVector
		}
		if _, exists := seen[record.Metadata.ChunkID]; exists {
			return vectorstore.ErrInvalidRecord
		}
		seen[record.Metadata.ChunkID] = struct{}{}
	}
	if err := s.CreateIndex(ctx); err != nil {
		return err
	}

	operationCtx, cancel := context.WithTimeout(ctx, s.operationTimeout)
	defer cancel()
	associationKey := s.documentAssociationKey(userID, documentID)
	oldIDs, err := s.client.SMembers(operationCtx, associationKey).Result()
	if err != nil {
		return fmt.Errorf("read document vector members: %w", err)
	}
	oldSet := make(map[string]struct{}, len(oldIDs))
	for _, chunkID := range oldIDs {
		oldSet[chunkID] = struct{}{}
	}

	added := make([]string, 0, len(records))
	vectorPipeline := s.client.Pipeline()
	for _, record := range records {
		attributes, err := json.Marshal(record.Metadata)
		if err != nil {
			vectorPipeline.Discard()
			return fmt.Errorf("marshal chunk metadata: %w", err)
		}
		vectorPipeline.VAddWithArgs(
			operationCtx,
			s.vectorKey,
			record.Metadata.ChunkID,
			&redis.VectorFP32{Val: encodeFP32(record.Vector)},
			&redis.VAddArgs{NoQuant: true, SetAttr: string(attributes)},
		)
		added = append(added, record.Metadata.ChunkID)
	}
	if _, err := vectorPipeline.Exec(operationCtx); err != nil {
		s.cleanupNewVectors(added, oldSet)
		return fmt.Errorf("upsert document chunk vectors: %w", err)
	}
	pipeline := s.client.TxPipeline()
	for _, oldID := range oldIDs {
		if _, keep := seen[oldID]; !keep {
			pipeline.VRem(operationCtx, s.vectorKey, oldID)
		}
	}
	pipeline.Del(operationCtx, associationKey)
	newIDs := make([]any, 0, len(records))
	for _, record := range records {
		newIDs = append(newIDs, record.Metadata.ChunkID)
	}
	pipeline.SAdd(operationCtx, associationKey, newIDs...)
	if _, err := pipeline.Exec(operationCtx); err != nil {
		s.cleanupNewVectors(added, oldSet)
		return fmt.Errorf("commit document vector members: %w", err)
	}
	return nil
}

func (s *Store) Search(ctx context.Context, userID uint64, vector []float32, topK int) ([]vectorstore.SearchResult, error) {
	if userID == 0 || len(vector) != s.dimension {
		return nil, vectorstore.ErrInvalidVector
	}
	if topK <= 0 {
		return nil, vectorstore.ErrInvalidRecord
	}
	operationCtx, cancel := context.WithTimeout(ctx, s.operationTimeout)
	defer cancel()
	exists, err := s.client.Exists(operationCtx, s.vectorKey).Result()
	if err != nil {
		return nil, fmt.Errorf("check vector set: %w", err)
	}
	if exists == 0 {
		return []vectorstore.SearchResult{}, nil
	}
	values, err := s.client.VSimWithArgsWithScoresWithAttribs(
		operationCtx,
		s.vectorKey,
		&redis.VectorFP32{Val: encodeFP32(vector)},
		&redis.VSimArgs{
			Count: int64(topK), Truth: s.exactSearch,
			Filter: fmt.Sprintf(".user_id == %d", userID),
		},
	).Result()
	if err != nil {
		return nil, fmt.Errorf("search vector set: %w", err)
	}
	results := make([]vectorstore.SearchResult, 0, len(values))
	for _, value := range values {
		if value.Attribs == nil {
			return nil, fmt.Errorf("search result %q has no metadata", value.Name)
		}
		var metadata vectorstore.ChunkMetadata
		if err := json.Unmarshal([]byte(*value.Attribs), &metadata); err != nil {
			return nil, fmt.Errorf("decode search result %q metadata: %w", value.Name, err)
		}
		if metadata.UserID != userID || metadata.ChunkID != value.Name {
			return nil, fmt.Errorf("search result metadata mismatch for %q", value.Name)
		}
		// Redis Vector Set reports cosine similarity normalized to [0, 1].
		// The application contract uses the conventional [-1, 1] range so the
		// same threshold has identical meaning in Redis and deterministic tests.
		cosineSimilarity := value.Score*2 - 1
		if cosineSimilarity > 1 {
			cosineSimilarity = 1
		} else if cosineSimilarity < -1 {
			cosineSimilarity = -1
		}
		results = append(results, vectorstore.SearchResult{Metadata: metadata, Score: cosineSimilarity})
	}
	return results, nil
}

func (s *Store) ListDocumentChunks(ctx context.Context, userID uint64, documentID string) ([]vectorstore.ChunkMetadata, error) {
	return s.listDocumentChunks(ctx, userID, documentID, s.documentAssociationKey(userID, documentID), false)
}

func (s *Store) listDocumentChunks(
	ctx context.Context,
	userID uint64,
	documentID string,
	associationKey string,
	allowLegacyOwner bool,
) ([]vectorstore.ChunkMetadata, error) {
	if userID == 0 || strings.TrimSpace(documentID) == "" {
		return nil, vectorstore.ErrInvalidRecord
	}
	operationCtx, cancel := context.WithTimeout(ctx, s.operationTimeout)
	defer cancel()
	chunkIDs, err := s.client.SMembers(operationCtx, associationKey).Result()
	if err != nil {
		return nil, fmt.Errorf("read document vector members: %w", err)
	}
	if len(chunkIDs) == 0 {
		return []vectorstore.ChunkMetadata{}, nil
	}
	pipeline := s.client.Pipeline()
	commands := make([]*redis.StringCmd, 0, len(chunkIDs))
	for _, chunkID := range chunkIDs {
		commands = append(commands, pipeline.VGetAttr(operationCtx, s.vectorKey, chunkID))
	}
	if _, err := pipeline.Exec(operationCtx); err != nil {
		return nil, fmt.Errorf("read document chunk metadata: %w", err)
	}
	chunks := make([]vectorstore.ChunkMetadata, 0, len(commands))
	for index, command := range commands {
		value, err := command.Result()
		if err != nil {
			return nil, fmt.Errorf("read chunk %q metadata: %w", chunkIDs[index], err)
		}
		var metadata vectorstore.ChunkMetadata
		if err := json.Unmarshal([]byte(value), &metadata); err != nil {
			return nil, fmt.Errorf("decode chunk %q metadata: %w", chunkIDs[index], err)
		}
		ownerMatches := metadata.UserID == userID || (allowLegacyOwner && metadata.UserID == 0)
		if !ownerMatches || metadata.ChunkID != chunkIDs[index] || metadata.DocumentID != documentID {
			return nil, fmt.Errorf("document chunk metadata mismatch for %q", chunkIDs[index])
		}
		chunks = append(chunks, metadata)
	}
	sort.Slice(chunks, func(left, right int) bool {
		if chunks[left].Ordinal == chunks[right].Ordinal {
			return chunks[left].ChunkID < chunks[right].ChunkID
		}
		return chunks[left].Ordinal < chunks[right].Ordinal
	})
	return chunks, nil
}

func (s *Store) DeleteDocument(ctx context.Context, userID uint64, documentID string) error {
	if userID == 0 || strings.TrimSpace(documentID) == "" {
		return vectorstore.ErrInvalidRecord
	}
	associationKey := s.documentAssociationKey(userID, documentID)
	chunks, err := s.listDocumentChunks(ctx, userID, documentID, associationKey, false)
	if err != nil {
		return err
	}
	if len(chunks) == 0 {
		// Pre-authentication vectors used an unscoped association key and have
		// no user_id metadata. The knowledge service authorizes the document in
		// MySQL before cleanup, while retrieval never reads this fallback.
		associationKey = s.documentPrefix + documentID
		chunks, err = s.listDocumentChunks(ctx, userID, documentID, associationKey, true)
		if err != nil {
			return err
		}
	}
	operationCtx, cancel := context.WithTimeout(ctx, s.operationTimeout)
	defer cancel()
	if len(chunks) == 0 {
		return nil
	}
	pipeline := s.client.TxPipeline()
	for _, chunk := range chunks {
		pipeline.VRem(operationCtx, s.vectorKey, chunk.ChunkID)
	}
	pipeline.Del(operationCtx, associationKey)
	if _, err := pipeline.Exec(operationCtx); err != nil {
		return fmt.Errorf("delete document vectors: %w", err)
	}
	return nil
}

func (s *Store) documentAssociationKey(userID uint64, documentID string) string {
	return fmt.Sprintf("%s%d:%s", s.documentPrefix, userID, documentID)
}

func (s *Store) cleanupNewVectors(added []string, oldSet map[string]struct{}) {
	ctx, cancel := context.WithTimeout(context.Background(), s.operationTimeout)
	defer cancel()
	for _, chunkID := range added {
		if _, existed := oldSet[chunkID]; !existed {
			_ = s.client.VRem(ctx, s.vectorKey, chunkID).Err()
		}
	}
}

func encodeFP32(vector []float32) []byte {
	encoded := make([]byte, len(vector)*4)
	for index, value := range vector {
		binary.LittleEndian.PutUint32(encoded[index*4:], math.Float32bits(value))
	}
	return encoded
}

func sameManifest(stored, expected map[string]string) bool {
	if len(stored) != len(expected) {
		return false
	}
	for key, value := range expected {
		if stored[key] != value {
			return false
		}
	}
	return true
}

func manifestFingerprint(manifest map[string]string) string {
	keys := []string{"index_version", "embedding_model", "dimension", "chunk_version", "algorithm", "distance", "storage"}
	hash := sha256.New()
	for _, key := range keys {
		hash.Write([]byte(key))
		hash.Write([]byte{'='})
		hash.Write([]byte(manifest[key]))
		hash.Write([]byte{0})
	}
	return hex.EncodeToString(hash.Sum(nil))[:16]
}

var _ vectorstore.Store = (*Store)(nil)
var _ vectorstore.Searcher = (*Store)(nil)
