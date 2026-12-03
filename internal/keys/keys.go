package keys

import (
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
)

// Роли ключей (spec §8): root подписывает config и release, config и release
// подписывают свои тела.
const (
	RoleRoot    = "root"
	RoleConfig  = "config"
	RoleRelease = "release"
)

// KeyPair — приватный ключ лежит только на Enigma (root) и на сервере
// (config/release); в агенте публичные ключи (spec §8).
type KeyPair struct {
	Role   string
	Priv   ed25519.PrivateKey
	Public ed25519.PublicKey
}

var roleRe = regexp.MustCompile(`^(root|config|release)$`)

func ValidRole(role string) bool { return roleRe.MatchString(role) }

// Gen создаёт пару для роли.
func Gen(role string) (*KeyPair, error) {
	if !ValidRole(role) {
		return nil, fmt.Errorf("роль %q не входит в root/config/release", role)
	}
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		return nil, err
	}
	return &KeyPair{Role: role, Priv: priv, Public: pub}, nil
}

func Sign(priv ed25519.PrivateKey, payload []byte) string {
	return hex.EncodeToString(ed25519.Sign(priv, payload))
}

func Verify(pub ed25519.PublicKey, payload []byte, sig string) bool {
	b, err := hex.DecodeString(sig)
	if err != nil {
		return false
	}
	return ed25519.Verify(pub, payload, b)
}

// EncodePublic / DecodePublic — публичный ключ как hex-строка: он вшивается в
// агент (spec §8).
func EncodePublic(pub ed25519.PublicKey) string { return hex.EncodeToString(pub) }

func DecodePublic(s string) (ed25519.PublicKey, error) {
	b, err := hex.DecodeString(s)
	if err != nil {
		return nil, err
	}
	if len(b) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("публичный ключ %d байт, нужно 32", len(b))
	}
	return ed25519.PublicKey(b), nil
}

// SavePrivate writes the key with mode 0600; the parent directory is created
// with mode 0700 (spec §16).
func SavePrivate(path string, priv ed25519.PrivateKey) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return os.WriteFile(path, priv, 0600)
}

func LoadPrivate(path string) (ed25519.PrivateKey, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(b) != ed25519.PrivateKeySize {
		return nil, fmt.Errorf("файл ключа %d байт, нужно 64", len(b))
	}
	return ed25519.PrivateKey(b), nil
}

// Keyring — публичные ключи ролей и их версии авторизации.
// Keyring — публичные ключи ролей, авторизованные root. Это и есть root.json:
// единственный источник доверия, который читают agent, CLI и сервер (spec §18).
type Keyring struct {
	Keys    map[string]ed25519.PublicKey `json:"keys"`
	AuthVer map[string]int               `json:"auth_version"`
	Sigs    map[string]string            `json:"signatures"`
}

func NewKeyring() *Keyring {
	return &Keyring{Keys: map[string]ed25519.PublicKey{}, AuthVer: map[string]int{},
		Sigs: map[string]string{}}
}

// Marshal — root.json в виде, который публикуется в репозиторий.
func (k *Keyring) Marshal() []byte {
	b, err := json.MarshalIndent(k, "", "  ")
	if err != nil {
		return nil
	}
	return b
}

// Load — чтение root.json. Без root-ключа ключ не принимается: доверие
// начинается с него, и молчаливая пустая база означала бы «доверяем всем».
func Load(b []byte) (*Keyring, error) {
	k := NewKeyring()
	if err := json.Unmarshal(b, k); err != nil {
		return nil, err
	}
	if len(k.Keys[RoleRoot]) == 0 {
		return nil, ErrNotAuthorized
	}
	if k.Sigs == nil {
		k.Sigs = map[string]string{}
	}
	return k, nil
}

// Authorize — root подписывает новый ключ роли. Подпись рассчитывается по
// каноническому телу: роль + ключ + версия.
func CanonicalAuth(role string, pub ed25519.PublicKey, version int) []byte {
	return []byte(fmt.Sprintf("%s|%s|%d", role, EncodePublic(pub), version))
}

func (k *Keyring) Authorize(role string, pub ed25519.PublicKey, version int, signature string, rootPriv ed25519.PrivateKey) error {
	if !ValidRole(role) {
		return fmt.Errorf("роль %q не подписывается root-ключом", role)
	}
	if len(k.Keys[RoleRoot]) == 0 {
		// root не зарегистрирован: доверия нет, подпись проверять нечем
		return ErrNotAuthorized
	}
	if version <= k.AuthVer[role] {
		return fmt.Errorf("версия авторизации %d не выше принятой %d: %w", version, k.AuthVer[role], ErrVersionRegress)
	}
	if !Verify(k.Keys[RoleRoot], CanonicalAuth(role, pub, version), signature) {
		return ErrNotAuthorized
	}
	k.Keys[role] = pub
	k.AuthVer[role] = version
	k.Sigs[role] = signature
	return nil
}

// VerifyChain проверяет тело: публичный ключ роли, которую авторизовал root.
// Единственный источник чтения — keyring (spec §18): agent, CLI, сервер
// используют одну функцию.
func (k *Keyring) VerifyChain(role string, payload []byte, signature string) bool {
	pub, ok := k.Keys[role]
	if !ok {
		return false
	}
	if role == RoleRoot {
		return Verify(pub, payload, signature)
	}
	if k.AuthVer[role] == 0 {
		return false
	}
	return Verify(pub, payload, signature)
}

// SignWith — подпись тела ключом роли; вызов проверяет роль.
func SignWith(priv ed25519.PrivateKey, role string, payload []byte) (string, error) {
	if !ValidRole(role) {
		return "", fmt.Errorf("роль %q", role)
	}
	return Sign(priv, payload), nil
}

// ErrNotAuthorized — подпись не от root-ключа (spec §9: config_rejected).
var ErrNotAuthorized = errors.New("signature is not authorized by root")

// ErrVersionRegress — версия ниже принятой: анти-откат (spec §8).
var ErrVersionRegress = errors.New("version regress")

// ConfigVersion извлекает config_version; сравнение — единственная функция
// для agent, CLI и сервера.
func ConfigVersion(body []byte) (int, error) {
	m := regexp.MustCompile(`"config_version"\s*:\s*(\d+)`).FindSubmatch(body)
	if m == nil {
		return 0, errors.New("config_version отсутствует")
	}
	return strconv.Atoi(string(m[1]))
}

// ReleaseVersion извлекает version канала.
func ReleaseVersion(body []byte) (string, error) {
	m := regexp.MustCompile(`"version"\s*:\s*"([0-9.]+)"`).FindSubmatch(body)
	if m == nil {
		return "", errors.New("version отсутствует")
	}
	return string(m[1]), nil
}

// CompareVersions — семантическое сравнение: 1.10 > 1.9.
func CompareVersions(a, b string) int {
	as, bs := splitVersion(a), splitVersion(b)
	for i := 0; i < len(as) && i < len(bs); i++ {
		if as[i] != bs[i] {
			if as[i] > bs[i] {
				return 1
			}
			return -1
		}
	}
	switch {
	case len(as) > len(bs):
		return 1
	case len(as) < len(bs):
		return -1
	}
	return 0
}

func splitVersion(v string) []int {
	var out []int
	for _, part := range splitDots(v) {
		n, err := strconv.Atoi(part)
		if err != nil {
			out = append(out, 0)
			continue
		}
		out = append(out, n)
	}
	return out
}

func splitDots(v string) []string {
	var out []string
	cur := ""
	for _, c := range v {
		if c == '.' {
			out = append(out, cur)
			cur = ""
			continue
		}
		cur += string(c)
	}
	out = append(out, cur)
	return out
}

// AcceptRelease — монотонность версии канала: ниже принятого не принимается.
func AcceptRelease(current, incoming string) bool {
	return CompareVersions(incoming, current) > 0
}

// SortedRoles — порядок обхода keyring (для вывода и тестов).
func (k *Keyring) SortedRoles() []string {
	var roles []string
	for r := range k.Keys {
		roles = append(roles, r)
	}
	sort.Strings(roles)
	return roles
}
