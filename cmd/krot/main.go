package main

import (
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ZaininDH/krot/internal/api"
	"github.com/ZaininDH/krot/internal/geo"
	"github.com/ZaininDH/krot/internal/keys"
	"github.com/ZaininDH/krot/internal/store"
	"golang.org/x/crypto/bcrypt"
)

// krot — сервер учёта офисной техники. Один порт отдаёт панель и API (spec §2).
func main() {
	flag.Usage = usage
	flag.Parse()
	if flag.NArg() < 1 {
		usage()
		os.Exit(2)
	}
	switch flag.Arg(0) {
	case "serve":
		serve()
	case "admin":
		admin(flag.Args()[1:])
	case "keygen":
		keygen(flag.Args()[1:])
	case "sign":
		signCmd(flag.Args()[1:])
	case "verify":
		verifyCmd(flag.Args()[1:])
	case "authorize":
		authorizeCmd(flag.Args()[1:])
	case "check":
		checkCmd(flag.Args()[1:])
	case "publish":
		publishCmd(flag.Args()[1:])
	case "export":
		exportCmd(flag.Args()[1:])
	case "import":
		importCmd(flag.Args()[1:])
	case "migrate-db":
		migrateCmd(flag.Args()[1:])
	case "geo-update":
		geoUpdate(flag.Args()[1:])
	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `krot <команда>
  serve                     сервер: панель и API на одном порту
  admin add <login> <пароль> [role]   первый аккаунт панели
  admin passwd <login> <пароль>       сменить пароль аккаунта панели
  keygen <root|config|release>        ключ роли
  sign <key> <file>                   подпись Ed25519
  verify <key> <file> <sig>           проверка подписи
  authorize <config|release>           root подписывает ключ роли
  check <role> <file> <sig|@файл>       проверка цепочки по root.json
  publish [-at <путь_в_репозитории>] <файл> [<файл.sig>]   публикация в публичный репозиторий
  export <file>                       выгрузить устройства, credential, историю
  import <file>                       загрузить выгрузку
  migrate-db <из> <в>                 SQLite -> PostgreSQL
  geo-update -from <файл.mmdb>         установить офлайн-базу GeoLite2`)
}

// dataDir — каталог данных: база, секрет сессий, ключи, geo-файл.
func dataDir() string {
	dir := os.Getenv("KROT_DATA")
	if dir == "" {
		dir = "/opt/krot/data"
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		fatal(err)
	}
	return dir
}

// openStore — база из окружения: KROT_DSN. Диалект берётся из префикса dsn
// (postgres:// — postgres), KROT_DIALECT задаёт его руками; без DSN — SQLite
// в dataDir. Ключи, секрет сессий и гео-файл всегда лежат в KROT_DATA.
func openStore() store.Store {
	dsn := os.Getenv("KROT_DSN")
	if dsn == "" {
		dsn = filepath.Join(dataDir(), "krot.db")
	}
	dialect := os.Getenv("KROT_DIALECT")
	if dialect == "" {
		dialect = dialectOf(dsn)
	}
	st, err := store.Open(dialect, dsn)
	if err != nil {
		fatal(err)
	}
	return st
}

// sessionSecret — секрет подписи cookie живёт в data; он не публикуется (spec §10).
func sessionSecret() []byte {
	path := filepath.Join(dataDir(), "session_secret")
	b, err := os.ReadFile(path)
	if err == nil && len(b) >= 16 {
		return b
	}
	b = api.NewSecret()
	if err := os.WriteFile(path, b, 0600); err != nil {
		fatal(err)
	}
	return b
}

// geoService — гео из офлайн-файла GeoLite2 (spec §12). Без базы гео молчит:
// репорты и панель работают, событий machine_left_office просто нет.
func geoService(st store.Store) api.GeoService {
	path := os.Getenv("KROT_MMDB")
	if path == "" {
		path = filepath.Join(dataDir(), "GeoLite2-City.mmdb")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "krot: гео выключено, %s недоступен\n", path)
		return nil
	}
	r, err := geo.Open(b)
	if err != nil {
		fmt.Fprintf(os.Stderr, "krot: гео выключено, %s — не MaxMind DB\n", path)
		return nil
	}
	return geo.NewService(r, st, 24*time.Hour)
}

// geoUpdate — установка базы. Лицензионный ключ MaxMind отложен, поэтому файл
// приходит снаружи; команда проверяет формат и кладёт его в data.
func geoUpdate(args []string) {
	fs := flag.NewFlagSet("geo-update", flag.ExitOnError)
	from := fs.String("from", "", "файл GeoLite2-City.mmdb")
	fs.Parse(args)
	if *from == "" {
		usage()
		os.Exit(2)
	}
	b, err := os.ReadFile(*from)
	if err != nil {
		fatal(err)
	}
	if _, err := geo.Open(b); err != nil {
		fatal(err)
	}
	dst := filepath.Join(dataDir(), "GeoLite2-City.mmdb")
	if err := os.WriteFile(dst, b, 0644); err != nil {
		fatal(err)
	}
	fmt.Fprintf(os.Stderr, "база установлена: %s (%d байт)\n", dst, len(b))
}

func serve() {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	port := fs.Int("port", 8010, "порт")
	panel := fs.String("panel", "", "каталог сборки панели (web/dist)")
	insecure := fs.Bool("insecure-cookie", false, "cookie без Secure: локальный http без TLS")
	fs.Parse(flag.Args()[1:])
	st := openStore()
	srv := api.NewServer(st, api.NewRateLimiter(api.DefaultLimits), geoService(st),
		os.Getenv("KROT_FLEET"), sessionSecret())
	if *panel != "" {
		srv.SetPanelDir(*panel)
	}
	if *insecure {
		srv.SetSecureCookie(false)
	}
	if token := os.Getenv("KROT_GITHUB_TOKEN"); token != "" {
		srv.SetPublisher(api.NewGitHubPublisher(token, os.Getenv("KROT_REPO")))
	}
	if keyPath := os.Getenv("KROT_CONFIG_KEY"); keyPath != "" {
		priv, err := keys.LoadPrivate(keyPath)
		if err == nil {
			srv.SetConfigSigner(func(body []byte) (string, error) {
				return keys.Sign(priv, body), nil
			})
		}
	}
	// релизы агента: подпись канала release-ключом и раздача бинарников
	// из каталога (план релизов 2026-12-16)
	if keyPath := os.Getenv("KROT_RELEASE_KEY"); keyPath != "" {
		priv, err := keys.LoadPrivate(keyPath)
		if err == nil {
			srv.SetReleaseSigner(func(body []byte) (string, error) {
				return keys.Sign(priv, body), nil
			})
		}
	}
	srv.SetReleaseDir(filepath.Join(dataDir(), "releases"))
	srv.SetRootFile(filepath.Join(dataDir(), "root.json"))
	srv.SetSetupDir(filepath.Join(dataDir(), "setup"))
	addr := fmt.Sprintf(":%d", *port)
	fmt.Fprintf(os.Stderr, "krot serve на %s, данные %s\n", addr, dataDir())
	if err := http.ListenAndServe(addr, srv.Routes()); err != nil {
		fatal(err)
	}
}

func admin(args []string) {
	// passwd: пароль аккаунта панели меняется без пересоздания (login
	// уникальный). Пароль та же длина, что требует панель.
	if len(args) >= 3 && args[0] == "passwd" {
		if len(args[2]) < api.MinPasswordLength {
			fatal(fmt.Errorf("пароль не короче %d знаков", api.MinPasswordLength))
		}
		st := openStore()
		user, err := st.UserByLogin(args[1])
		if err != nil {
			fatal(err)
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(args[2]), bcrypt.DefaultCost)
		if err != nil {
			fatal(err)
		}
		if err := st.UpdateUserPassword(user.ID, string(hash)); err != nil {
			fatal(err)
		}
		fmt.Printf("пароль %s обновлён, роль %s\n", user.Login, user.Role)
		return
	}
	if len(args) < 3 || args[0] != "add" {
		usage()
		os.Exit(2)
	}
	role := "operator"
	if len(args) > 3 {
		role = args[3]
	}
	if role != "viewer" && role != "operator" {
		fatal(fmt.Errorf("role: viewer/operator"))
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(args[2]), bcrypt.DefaultCost)
	if err != nil {
		fatal(err)
	}
	st := openStore()
	user, err := st.NewUser(args[1], string(hash), role)
	if err != nil {
		fatal(err)
	}
	fmt.Printf("аккаунт %s, роль %s\n", user.Login, user.Role)
}

func keygen(args []string) {
	role := "root"
	if len(args) > 0 {
		role = args[0]
	}
	kp, err := keys.Gen(role)
	if err != nil {
		fatal(err)
	}
	path := filepath.Join(dataDir(), role+".key")
	if err := keys.SavePrivate(path, kp.Priv); err != nil {
		fatal(err)
	}
	pubPath := filepath.Join(dataDir(), role+".pub")
	if err := os.WriteFile(pubPath, []byte(keys.EncodePublic(kp.Public)), 0600); err != nil {
		fatal(err)
	}
	fmt.Printf("ключ %s: %s\nпубличный: %s\nфайл: %s\n", role, keys.EncodePublic(kp.Public),
		keys.EncodePublic(kp.Public), path)
	if role != "root" {
		fmt.Println("авторизовать ключ должен root: krot authorize", role)
	}
}

func signCmd(args []string) {
	if len(args) < 2 {
		usage()
		os.Exit(2)
	}
	priv, err := keys.LoadPrivate(args[0])
	if err != nil {
		fatal(err)
	}
	body, err := os.ReadFile(args[1])
	if err != nil {
		fatal(err)
	}
	fmt.Println(keys.Sign(priv, body))
}

func verifyCmd(args []string) {
	if len(args) < 3 {
		usage()
		os.Exit(2)
	}
	pub, err := keys.DecodePublic(args[0])
	if err != nil {
		fatal(err)
	}
	body, err := os.ReadFile(args[1])
	if err != nil {
		fatal(err)
	}
	sig := strings.TrimSpace(args[2])
	if !keys.Verify(pub, body, sig) {
		fmt.Println("подпись не проходит")
		os.Exit(1)
	}
	fmt.Println("подпись проходит")
}

// publishCmd: файл в репозиторий. Путь внутри репозитория задаётся -at:
// канал лежит в releases/, а локальный файл лежит в каталоге сборки, и
// filepath.Base даёт имя в корне репозитория — публикация уезжала не туда.
func publishCmd(args []string) {
	fs := flag.NewFlagSet("publish", flag.ExitOnError)
	at := fs.String("at", "", "путь внутри репозитория (например releases/stable.json)")
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "publish [-at <путь_в_репозитории>] <файл> [<файл.sig>]")
	}
	if len(args) < 1 {
		usage()
		os.Exit(2)
	}
	if err := fs.Parse(args); err != nil {
		fatal(err)
	}
	if fs.NArg() < 1 {
		fs.Usage()
		os.Exit(2)
	}
	file := fs.Arg(0)
	body, err := os.ReadFile(file)
	if err != nil {
		fatal(err)
	}
	token := os.Getenv("KROT_GITHUB_TOKEN")
	repo := os.Getenv("KROT_REPO")
	if token == "" || repo == "" {
		fatal(fmt.Errorf("нужны KROT_GITHUB_TOKEN и KROT_REPO"))
	}
	pub := api.NewGitHubPublisher(token, repo)
	name := *at
	if name == "" {
		name = filepath.Base(file)
	}
	if err := pub.Publish(name, body, "krot publish "+name, "krot-cli"); err != nil {
		fatal(err)
	}
	fmt.Println("опубликовано:", name)
	if fs.NArg() > 1 {
		sig, err := os.ReadFile(fs.Arg(1))
		if err != nil {
			fatal(err)
		}
		// подпись кладётся рядом с файлом: releases/stable.sig
		signame := name + ".sig"
		if i := strings.LastIndex(name, "."); i >= 0 {
			signame = name[:i] + ".sig"
		}
		if err := pub.Publish(signame, sig, "krot publish "+signame, "krot-cli"); err != nil {
			fatal(err)
		}
		fmt.Println("опубликовано:", signame)
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "krot:", err)
	os.Exit(1)
}
