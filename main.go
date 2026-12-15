package main

import (
	"errors"
	"fmt"
	"github.com/agnivade/levenshtein"
	"github.com/joho/godotenv"
	"golang.org/x/text/unicode/norm"
	"gopkg.in/telebot.v3"
	"html"
	"log"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

func normalizeBrand(value string) string {
	value = strings.ToLower(value)
	value = norm.NFD.String(value)

	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return -1
	}, value)
}

func transliterate(value string) string {

	replacer := strings.NewReplacer(
		"а", "a",
		"б", "b",
		"в", "v",
		"г", "g",
		"д", "d",
		"е", "e",
		"ё", "e",
		"ж", "zh",
		"з", "z",
		"и", "i",
		"й", "y",
		"к", "k",
		"л", "l",
		"м", "m",
		"н", "n",
		"о", "o",
		"п", "p",
		"р", "r",
		"с", "s",
		"т", "t",
		"у", "u",
		"ф", "f",
		"х", "h",
		"ц", "ts",
		"ч", "ch",
		"ш", "sh",
		"щ", "shch",
		"ъ", "",
		"ы", "y",
		"ь", "",
		"э", "e",
		"ю", "yu",
		"я", "ya",
	)

	return replacer.Replace(strings.ToLower(value))
}

func phoneticNormalize(value string) string {

	value = normalizeBrand(transliterate(value))

	replacer := strings.NewReplacer(
		"ch", "sh",
		"ph", "f",
		"que", "k",
		"qu", "k",
		"ck", "k",
		"c", "k",
		"w", "v",
		"ee", "i",
		"oo", "u",
	)

	return replacer.Replace(value)
}

func findBrandMatch(text string, brands []Brand) (Brand, bool) {
	query := normalizeBrand(transliterate(text))
	if query == "" {
		return Brand{}, false
	}

	phoneticQuery := phoneticNormalize(query)
	var phoneticMatch Brand
	matchCount := 0
	for _, brand := range brands {
		if query == normalizeBrand(brand.Name) || query == normalizeBrand(brand.ID) {
			return brand, true
		}
		if phoneticQuery == phoneticNormalize(brand.Name) || phoneticQuery == phoneticNormalize(brand.ID) {
			phoneticMatch = brand
			matchCount++
		}
	}
	return phoneticMatch, matchCount == 1
}

func parseBatchQuery(text string, brands []Brand) (Brand, string, bool) {
	parts := strings.Fields(text)
	if len(parts) < 2 {
		return Brand{}, "", false
	}
	if _, found := findBrandMatch(text, brands); found {
		return Brand{}, "", false
	}

	last := len(parts) - 1
	brand, found := findBrandMatch(strings.Join(parts[:last], " "), brands)
	return brand, parts[last], found
}

type SearchResult struct {
	Brand string
	Score int
}

func searchBrands(query string, brands []Brand, matchID bool) []SearchResult {
	phoneticQuery := phoneticNormalize(query)
	var results []SearchResult

	for _, brand := range brands {

		normalized := normalizeBrand(brand.Name)

		score := -1

		switch {
		case strings.HasPrefix(normalized, query):
			score = 0

		case strings.Contains(normalized, query):
			score = 10

		default:
			distance := levenshtein.ComputeDistance(
				phoneticQuery,
				phoneticNormalize(brand.Name),
			)

			if matchID && brand.ID != "" {
				distance = min(distance, levenshtein.ComputeDistance(phoneticQuery, phoneticNormalize(brand.ID)))
			}
			if distance <= 2 {
				score = 20 + distance
			}
		}

		if score >= 0 {
			results = append(results, SearchResult{
				Brand: brand.Name,
				Score: score,
			})
		}
	}

	sort.SliceStable(results, func(i, j int) bool {
		if results[i].Score == results[j].Score {
			return len([]rune(results[i].Brand)) <
				len([]rune(results[j].Brand))
		}

		return results[i].Score < results[j].Score
	})
	return results[:min(6, len(results))]
}

func suggestBatchBrands(text string, brands []Brand) (string, []SearchResult) {
	parts := strings.Fields(text)
	if len(parts) < 2 {
		return "", nil
	}
	code := parts[len(parts)-1]
	// A digit distinguishes a likely code from ordinary multiword brand searches.
	if !strings.ContainsFunc(code, unicode.IsDigit) {
		return "", nil
	}
	if _, found := findBrandMatch(text, brands); found {
		return "", nil
	}
	query := normalizeBrand(transliterate(strings.Join(parts[:len(parts)-1], " ")))
	if len([]rune(query)) < 3 {
		return "", nil
	}
	return code, searchBrands(query, brands, true)
}

type pendingBatchQuery struct {
	code    string
	choices map[string]Brand
}

func main() {
	godotenv.Load()

	token := os.Getenv("BOT_TOKEN")

	if token == "" {
		log.Fatal("Ошибка: токен не найден")
	}

	brands, err := fetchBrands()
	if err != nil {
		log.Fatal("Ошибка загрузки справочника CosmeScan: ", err)
	}
	if len(brands) == 0 {
		log.Fatal("CosmeScan вернул пустой справочник брендов")
	}
	fmt.Println("Получено брендов CosmeScan:", len(brands))

	bot, err := telebot.NewBot(telebot.Settings{
		Token: token,
		Poller: &telebot.LongPoller{
			Timeout: 10 * time.Second,
		},
	})

	if err != nil {
		log.Fatal(err)
	}

	menu := &telebot.ReplyMarkup{
		ResizeKeyboard: true,
	}

	menu.Reply(
		menu.Row(menu.Text("✨ Проверить батч-код")),
		menu.Row(menu.Text("📦 Где найти батч-код")),
		menu.Row(menu.Text("🌸 О боте")),
	)

	// An empty brand means the user is searching the catalog.
	var selectedBrands sync.Map
	var pendingBrandChanges sync.Map
	var pendingBatchQueries sync.Map

	bot.Handle("/start", func(c telebot.Context) error {

		pendingBrandChanges.Delete(c.Sender().ID)
		pendingBatchQueries.Delete(c.Sender().ID)
		selectedBrands.Store(c.Sender().ID, Brand{})

		return c.Send(
			"🌿 Добро пожаловать в CosmoCode\n\n"+
				"Введи название бренда или напиши бренд и код, например: диор 2C39",
			menu,
		)
	})

	bot.Handle("🌸 О боте", func(c telebot.Context) error {
		return c.Send(
			"🌿 <b>CosmoCode</b>\n\n"+
				"Твой помощник в проверке косметики и парфюмерии\n\n"+
				"🔍 <b>Возможности бота</b>\n\n"+
				"• Проверка батч-кодов\n"+
				"• Определение даты производства\n"+
				"• Расчёт ориентировочного срока годности\n\n"+
				"🔗 <b>Источник данных</b>\n\n"+
				"Для проверки батч-кодов используются данные сервиса "+
				"<a href=\"https://cosmescan.com\">CosmeScan</a>\n\n"+
				"ℹ️ CosmoCode — независимый Telegram-бот, не являющийся официальным приложением CosmeScan\n\n"+
				"⚠️ Результаты проверки носят информационный характер",
			menu,
			telebot.ModeHTML,
			telebot.NoPreview,
		)
	})

	bot.Handle("📦 Где найти батч-код", func(c telebot.Context) error {
		return c.Send(
			"Батч-код (Batch Code) — это код производственной партии косметического средства\n\n" +
				"📍 Где его искать\n" +
				"• На дне флакона\n" +
				"• На обратной стороне упаковки\n" +
				"• На нижней части коробки\n" +
				"• На запаянном крае тюбика\n\n" +
				"Батч-код может состоять из цифр и букв\n\n" +
				"Примеры: 5C39, 38X700, A25\n\n" +
				"⚠️ Не путай батч-код со штрихкодом товара",
		)
	})

	brandsMenu := &telebot.ReplyMarkup{
		ResizeKeyboard: true,
	}

	brandsMenu.Reply(
		brandsMenu.Row(
			brandsMenu.Text("⬅️ Главное меню"),
		),
	)

	bot.Handle("✨ Проверить батч-код", func(c telebot.Context) error {

		pendingBrandChanges.Delete(c.Sender().ID)
		pendingBatchQueries.Delete(c.Sender().ID)
		selectedBrands.Store(c.Sender().ID, Brand{})

		return c.Send(
			"🔎 Введи название бренда или его часть",
			brandsMenu,
		)
	})

	bot.Handle("⬅️ Главное меню", func(c telebot.Context) error {

		pendingBrandChanges.Delete(c.Sender().ID)
		pendingBatchQueries.Delete(c.Sender().ID)
		selectedBrands.Store(c.Sender().ID, Brand{})

		return c.Send(
			"Выбери нужное действие в меню или введи бренд",
			menu,
		)
	})

	batchMenu := &telebot.ReplyMarkup{
		ResizeKeyboard: true,
	}

	batchMenu.Reply(
		batchMenu.Row(batchMenu.Text("↩️ Выбрать другой бренд")),
		batchMenu.Row(batchMenu.Text("⬅️ Главное меню")),
	)

	brandsByName := make(map[string]Brand, len(brands))
	for _, brand := range brands {
		brandsByName[brand.Name] = brand
	}

	selectBrand := func(c telebot.Context, brand Brand) error {
		selectedBrands.Store(c.Sender().ID, brand)
		return c.Send(
			"✨ Выбранный бренд: "+brand.Name+"\n\n"+
				"Введи батч-код",
			batchMenu,
		)
	}

	confirmBrandMenu := &telebot.ReplyMarkup{ResizeKeyboard: true}
	confirmBrandMenu.Reply(
		confirmBrandMenu.Row(confirmBrandMenu.Text("Сменить бренд"), confirmBrandMenu.Text("Оставить текущий")),
	)
	bot.Handle("Сменить бренд", func(c telebot.Context) error {
		pending, found := pendingBrandChanges.LoadAndDelete(c.Sender().ID)
		if !found {
			return c.Send("Выбери действие в меню", menu)
		}
		return selectBrand(c, pending.(Brand))
	})
	bot.Handle("Оставить текущий", func(c telebot.Context) error {
		pendingBrandChanges.Delete(c.Sender().ID)
		return c.Send("Введи батч-код", batchMenu)
	})

	resultMenu := &telebot.ReplyMarkup{
		ResizeKeyboard: true,
	}

	resultMenu.Reply(
		resultMenu.Row(resultMenu.Text("🔁 Проверить другой код")),
		resultMenu.Row(resultMenu.Text("↩️ Выбрать другой бренд")),
		resultMenu.Row(resultMenu.Text("⬅️ Главное меню")),
	)

	checkBatch := func(c telebot.Context, selected Brand, batchCode string) error {
		if selected.ID == "" {
			return c.Send("Проверка для этого бренда недоступна. Выбери другой бренд", resultMenu)
		}

		result, err := decodeBatch(selected.ID, batchCode)
		var rateLimit *decodeRateLimitError
		if errors.As(err, &rateLimit) {
			return c.Send(batchRetryMessage(rateLimit.retryAfter), resultMenu)
		}
		if err != nil {
			log.Printf("Ошибка расшифровки CosmeScan для %s: %v", selected.ID, err)
			return c.Send("Не удалось получить ответ от CosmeScan. Попробуй позже", resultMenu)
		}

		if result.Status == batchStatusUnmapped {
			message := fmt.Sprintf(
				"⚠️ CosmeScan <b>не смог расшифровать</b> код %s для бренда %s\nСверь код и бренд с упаковкой",
				html.EscapeString(batchCode), html.EscapeString(selected.Name),
			)
			return c.Send(message, resultMenu, telebot.ModeHTML)
		}
		today := time.Now()
		table, err := renderBatchTable(batchResultRows(selected, batchCode, result, today), remainingShelfLife(result, today))
		if err != nil {
			return fmt.Errorf("отрисовка таблицы результата: %w", err)
		}
		return c.Send(&telebot.Photo{File: telebot.FromReader(table), Caption: fmt.Sprintf("🔗 Источник данных: <a href=%q>CosmeScan</a>", cosmeScanBaseURL)}, resultMenu, telebot.ModeHTML)
	}

	bot.Handle(telebot.OnText, func(c telebot.Context) error {
		pendingBrandChanges.Delete(c.Sender().ID)
		if saved, found := pendingBatchQueries.LoadAndDelete(c.Sender().ID); found {
			pending := saved.(pendingBatchQuery)
			if brand, chosen := pending.choices[c.Text()]; chosen {
				selectedBrands.Store(c.Sender().ID, brand)
				return checkBatch(c, brand, pending.code)
			}
		}

		if brand, code, found := parseBatchQuery(c.Text(), brands); found {
			selectedBrands.Store(c.Sender().ID, brand)
			return checkBatch(c, brand, code)
		}

		if code, suggestions := suggestBatchBrands(c.Text(), brands); len(suggestions) > 0 {
			markup := &telebot.ReplyMarkup{ResizeKeyboard: true}
			pending := pendingBatchQuery{code: code, choices: make(map[string]Brand, len(suggestions))}
			var rows []telebot.Row
			for _, suggestion := range suggestions {
				pending.choices[suggestion.Brand] = brandsByName[suggestion.Brand]
				rows = append(rows, markup.Row(markup.Text(suggestion.Brand)))
			}
			rows = append(rows, markup.Row(markup.Text("⬅️ Главное меню")))
			markup.Reply(rows...)
			pendingBatchQueries.Store(c.Sender().ID, pending)
			return c.Send("Уточни бренд, чтобы проверить батч-код "+code, markup)
		}

		value, _ := selectedBrands.Load(c.Sender().ID)
		selected, searching := value.(Brand)
		if selected.Name == "" {
			if brand, found := brandsByName[c.Text()]; found {
				return selectBrand(c, brand)
			}
		}

		if searching && selected.Name == "" {

			query := normalizeBrand(transliterate(c.Text()))
			if query == "" {
				return c.Send("Введи название бренда или его часть", brandsMenu)
			}

			var exactBrand Brand
			var wordMatches []Brand

			for _, brand := range brands {

				if normalizeBrand(brand.Name) == query {
					exactBrand = brand
					break
				}

				for _, word := range strings.Fields(brand.Name) {
					if normalizeBrand(word) == query {
						wordMatches = append(wordMatches, brand)
						break
					}
				}
			}

			if exactBrand.Name == "" && len(wordMatches) == 1 && len([]rune(query)) >= 4 {
				exactBrand = wordMatches[0]
			}

			if exactBrand.Name != "" {
				return selectBrand(c, exactBrand)
			}

			searchMenu := &telebot.ReplyMarkup{
				ResizeKeyboard: true,
			}

			results := searchBrands(query, brands, false)

			if len(results) == 0 {
				return c.Send(
					"Бренд не найден\n\nПопробуй ввести другое название",
					brandsMenu,
				)
			}

			var rows []telebot.Row

			for _, result := range results {
				rows = append(
					rows,
					searchMenu.Row(searchMenu.Text(result.Brand)),
				)
			}

			rows = append(
				rows,
				searchMenu.Row(searchMenu.Text("🔎 Ввести другой бренд")),
				searchMenu.Row(searchMenu.Text("⬅️ Главное меню")),
			)

			searchMenu.Reply(rows...)

			if results[0].Score >= 20 {
				return c.Send("🔎 Найдены похожие бренды", searchMenu)
			}

			return c.Send("✨ Выбери найденный бренд", searchMenu)
		}

		if selected.Name == "" {
			return c.Send("Сначала выбери бренд", menu)
		}
		if brand, found := findBrandMatch(c.Text(), brands); found && brand != selected {
			pendingBrandChanges.Store(c.Sender().ID, brand)
			return c.Send("Сменить бренд на "+brand.Name, confirmBrandMenu)
		}

		return checkBatch(c, selected, strings.TrimSpace(c.Text()))
	})

	bot.Handle("↩️ Выбрать другой бренд", func(c telebot.Context) error {

		pendingBrandChanges.Delete(c.Sender().ID)
		pendingBatchQueries.Delete(c.Sender().ID)
		selectedBrands.Store(c.Sender().ID, Brand{})

		return c.Send(
			"🔎 Введи название бренда",
			brandsMenu,
		)
	})

	bot.Handle("🔁 Проверить другой код", func(c telebot.Context) error {
		pendingBrandChanges.Delete(c.Sender().ID)
		pendingBatchQueries.Delete(c.Sender().ID)

		value, _ := selectedBrands.Load(c.Sender().ID)
		brand, _ := value.(Brand)

		if brand.Name == "" {
			return c.Send("Сначала выбери бренд", brandsMenu)
		}

		return c.Send(
			"✨ Выбранный бренд: "+brand.Name+"\n\n"+
				"Введи новый батч-код",
			batchMenu,
		)
	})

	bot.Handle("🔎 Ввести другой бренд", func(c telebot.Context) error {

		pendingBrandChanges.Delete(c.Sender().ID)
		pendingBatchQueries.Delete(c.Sender().ID)
		selectedBrands.Store(c.Sender().ID, Brand{})

		return c.Send(
			"🔎 Введи название бренда или его часть",
			brandsMenu,
		)
	})

	fmt.Println("CosmoCode запущен!")

	bot.Start()
}

func batchRetryMessage(delay time.Duration) string {
	if delay <= 0 {
		return "Попробуй снова чуть позже"
	}

	seconds := int64(delay / time.Second)
	if delay%time.Second != 0 {
		seconds++
	}
	minutes, seconds := seconds/60, seconds%60
	switch {
	case minutes == 0:
		return fmt.Sprintf("Попробуй снова через %d сек", seconds)
	case seconds == 0:
		return fmt.Sprintf("Попробуй снова через %d мин", minutes)
	default:
		return fmt.Sprintf("Попробуй снова через %d мин %d сек", minutes, seconds)
	}
}
