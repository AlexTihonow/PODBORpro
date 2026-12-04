package rules

import (
	"strings"

	"github.com/dlclark/regexp2"
)

// Словарь понятий для разбора русских (и смешанных) вакансий.
//
// Каждое понятие — это набор написаний, которые означают одно и то же, и вклад
// этого понятия в ветки дерева тегов. Шаблон в виде строки:
//   - пишется в нормализованном виде (нижний регистр, «е» вместо «ё»);
//   - `*` — любое окончание слова: «тестировщик*» ловит «тестировщика», «тестировщики»;
//   - пробел — любой разделитель или его отсутствие: «full stack» ловит
//     «fullstack», «full-stack», «full stack»;
//   - границы слова проверяются по Юникоду, поэтому работают и для кириллицы.
// Если строки мало, можно дать регулярное выражение через re(...): синтаксис .NET
// (regexp2), с lookbehind и lookahead; регистр не учитывается.
//
// Tags — пути без корня `it/` и вес понятия для ветки. IT — общий признак
// IT-вакансии без направления, NonIT — признак не-IT вакансии. Порядок весов важен:
// баллы складываются в том же порядке.

type pattern string

const rawPrefix = "\x00"

// re — шаблон, заданный регулярным выражением, а не строкой словаря.
func re(expr string) pattern { return pattern(rawPrefix + expr) }

type weight struct {
	Path  string
	Value float64
}

type Concept struct {
	ID    string
	Match []pattern
	Tags  []weight
	// Насколько слово в названии определяет роль: 2 — функция (тестировщик, аналитик,
	// DevOps), 1 — область разработки (backend, mobile, embedded), 0 — инструмент или
	// уточнение (язык, фреймворк, «тимлид»). В названии роль высшего уровня отсекает
	// направления, подсказанные словами уровнем ниже: «Python Developer (ML)» — это ML,
	// «Mobile QA Engineer» — это QA, а Python и Mobile только уточняют.
	Tier int
	// Тег-признак: добавляется вторым к основному направлению, если понятие встретилось
	// в названии («title») или в названии либо навыках («strong»).
	Attribute string
	// Только признак: не влияет на выбор направления. «AI-first» говорит, как работают,
	// а не кем: «AI-first Full-stack Developer» — fullstack + ai/assisted.
	Pure bool
	// Роль уступает направлениям из списка, если они тоже названы в названии (даже в
	// скобках): «Ведущий аналитик экспертной линии (SOC)» и «Application Security
	// Аналитик» — это безопасность, а не аналитика.
	YieldsTo []string
	// Каким тегом-признаком понятие добавляется (по умолчанию — его собственные Tags).
	// «Mobile QA Engineer (iOS/Android)» — это QA плюс общий тег mobile, а не mobile/ios.
	AttributeAs []string

	patterns []*regexp2.Regexp
}

const (
	IT    = "~it"
	NonIT = "~nonit"
)

var Concepts = []*Concept{
	// ——— Общие слова должности: дают перевод и признак IT, но не направление ———
	{ID: "developer", Match: []pattern{"разработчик*", "developer", "dev", "программист*", "programmer", "разработк*", "development", "кодер*", "coder"}, Tags: []weight{{IT, 1}}},
	{ID: "engineer", Match: []pattern{"инженер*", "engineer"}, Tags: []weight{{IT, 0.5}}},
	{ID: "architect", Match: []pattern{"архитектор*", "architect"}, Tags: []weight{{IT, 1}}},
	{ID: "specialist", Match: []pattern{"специалист*", "specialist", "эксперт*", "expert"}},
	{ID: "senior", Match: []pattern{"senior", "старш*", "ведущ*", "сеньор*", "синьор*"}},
	{ID: "middle", Match: []pattern{"middle", "мидл*"}},
	{ID: "junior", Match: []pattern{"junior", "младш*", "джун*", "начинающ*"}},
	{ID: "intern", Match: []pattern{"стажер*", "intern", "trainee", "практикант*"}},
	{ID: "head", Match: []pattern{"руководител*", "head", "директор*", "director"}},
	{ID: "team", Match: []pattern{"команд*", "групп*", "team", "отдел*"}},
	// ——— Направления (первый уровень дерева) ———
	{ID: "backend", Tier: 1, Match: []pattern{"backend", "back end", "бэкенд*", "бэкэнд*", "бекенд*", "бекэнд*", "серверн* разработ*", "server side"}, Tags: []weight{{"backend", 1}}},
	{ID: "frontend", Tier: 1, Match: []pattern{"frontend", "front end", "фронтенд*", "фронтэнд*", "фронт энд*", "верстальщик*", "верстк*", "ui developer"}, Tags: []weight{{"frontend", 1}}},
	{ID: "web", Tier: 1, Match: []pattern{"web разработ*", "веб разработ*", "web developer", "web программист*", "веб программист*"}, Tags: []weight{{"frontend", 0.5}, {"fullstack", 0.4}, {"backend", 0.2}}},
	{ID: "fullstack", Tier: 1, Match: []pattern{"full stack", "фулл стек*", "фул стек*", "фулстэк*", "фуллстэк*"}, Tags: []weight{{"fullstack", 1}}},
	{ID: "mobile", Tier: 1, Attribute: "title", AttributeAs: []string{"mobile"}, Match: []pattern{"mobile", "мобильн*", "мобильн* разработ*", "mobile developer", "mobile разработчик*"}, Tags: []weight{{"mobile", 1}}},
	{ID: "qa", Tier: 2, Match: []pattern{"qa", "тестировщик*", "тестирован*", "quality assurance", "quality engineer", "инженер* по тестировани*", "test engineer", "tester"}, Tags: []weight{{"qa", 1}}},
	{ID: "devops", Tier: 2, Match: []pattern{"devops", "dev ops", "инженер* linux", "linux engineer", "platform engineer", "платформенн* инженер*"}, Tags: []weight{{"devops", 1}}},
	{ID: "sre", Tier: 2, Match: []pattern{"sre", "site reliability", "reliability engineer"}, Tags: []weight{{"devops", 1}}},
	{ID: "sysadmin", Tier: 2, Match: []pattern{"системн* администратор*", "sysadmin", "system administrator", "администратор* linux", "linux администратор*", "администратор* windows", "администрировани* сервер*", "сетев* инженер*", "network engineer"}, Tags: []weight{{"devops", 1}}},
	{ID: "devsecops", Tier: 2, Match: []pattern{"devsecops", "dev sec ops"}, Tags: []weight{{"devops", 0.7}, {"security", 0.7}}},
	{ID: "ops", Tier: 2, Match: []pattern{"ops", "operations", "инфраструктур*", "infrastructure", "эксплуатаци*"}, Tags: []weight{{"devops", 0.7}}},
	{ID: "devops_tools", Match: []pattern{"kubernetes", "k8s", "terraform", "ansible", "helm", "openshift", "prometheus", "gitops", "ci cd"}, Tags: []weight{{"devops", 0.4}}},
	{ID: "analyst", Tier: 2, YieldsTo: []string{"security"}, Match: []pattern{"аналитик*", "analyst"}, Tags: []weight{{"analytics", 1}}},
	{ID: "support", Tier: 2, Match: []pattern{"техническ* поддержк*", "поддержк* пользовател*", "служб* поддержк*", "специалист* поддержк*", "инженер* поддержк*", "helpdesk", "help desk", "service desk", "servicedesk", "support engineer", "technical support", "инженер* сопровождени*", "сопровождени* систем*", "дежурн* инженер*", "1 линии", "2 линии", "первой линии", "второй линии"}, Tags: []weight{{"support", 1}}},
	{ID: "monitoring", Match: []pattern{"мониторинг*", "monitoring"}, Tags: []weight{{"support", 0.3}, {"devops", 0.3}}},
	{ID: "project_manager", Tier: 2, Match: []pattern{"руководител* проект*", "менеджер* проект*", "руководител* it проект*", "руководител* ит проект*", "менеджер* it проект*", "it project manager", "project manager", "delivery manager", "delivery lead", "scrum master", "agile coach", "руководител* проектн* офис*", "pmo"}, Tags: []weight{{"management", 1}}},
	{ID: "product_manager", Tier: 2, Match: []pattern{"product manager", "продакт менеджер*", "продакт*", "product owner", "менеджер* продукт*", "владел* продукт*", "cpo"}, Tags: []weight{{"management", 1}}},
	{ID: "engineering_manager", Tier: 2, Match: []pattern{"руководител* разработк*", "руководител* групп* разработк*", "руководител* отдел* разработк*", "руководител* команд* разработк*", "директор* по разработк*", "head of engineering", "head of development", "engineering manager", "technical manager", "технически* менеджер*", "delivery director", "технически* директор*", "cto", "it лидер*", "ит лидер*", "лидер* стрим*"}, Tags: []weight{{"management", 1}}},
	{ID: "management", Tier: 2, Match: []pattern{"руководител* направлени*", "директор* направлени*"}, Tags: []weight{{"management", 1}}},
	{ID: "teamlead", Match: []pattern{"team lead", "teamlead", "тимлид*", "тим лид*", "лидер* команд*", "tech lead", "техлид*", "техническ* лидер*", "head of", "team leader"}, Tags: []weight{{"management", 0.8}}},
	{ID: "manager", Match: []pattern{"менеджер*", "manager"}, Tags: []weight{{"management", 0.5}}},
	{ID: "design", Tier: 2, Match: []pattern{"дизайнер*", "designer", "ui ux", "ux ui", "ux", "figma", "веб дизайн*", "web design"}, Tags: []weight{{"design", 1}}},
	{ID: "security", Tier: 2, Match: []pattern{"информационн* безопасност*", "кибербезопасност*", "техническ* безопасност*", "защит* информаци*", "information security", "cyber security", "cybersecurity", "security engineer", "security lead", "security analyst", "infosec", "ciso", "иб", "сетев* безопасност*", "network security", "архитектор* безопасност*", "архитектор* иб", "security architect", "аналитик* иб", "аналитик* soc", "soc аналитик*", "security аналитик*"}, Tags: []weight{{"security", 1}}},
	{ID: "appsec", Tier: 2, Match: []pattern{"application security", "appsec", "безопасност* приложени*", "безопасн* разработк*", "sast", "dast", "secure code*", "secure development"}, Tags: []weight{{"security", 1}}},
	{ID: "soc", Tier: 2, Match: []pattern{"soc", "security operations", "siem", "экспертн* лини* soc", "мониторинг* иб", "мониторинг* информационн* безопасност*", "реагировани* на инцидент*", "инцидент* иб", "incident response"}, Tags: []weight{{"security", 1}}},
	{ID: "pentest", Tier: 2, Match: []pattern{"пентест*", "pentest*", "тестирован* на проникновени*", "penetration test*", "red team", "offensive security", "bug bounty"}, Tags: []weight{{"security", 1.5}}},
	{ID: "gamedev", Tier: 1, Attribute: "title", Match: []pattern{"gamedev", "game dev", "геймдев*", "game developer", "разработчик* игр", "разработк* игр", "игров*", "игров* движ*", "игров* студи*", "unity", "unity 3d", "unity3d", "unreal", "unreal engine", "ue4", "ue5", "godot", "cryengine", "cocos2d", "cocos2d x", "геймдизайнер*", "гейм дизайнер*", "game designer", "level designer", "левел дизайнер*", "technical artist", "технически* художник*"}, Tags: []weight{{"gamedev", 1}}},
	{ID: "game", Attribute: "title", Match: []pattern{"game", "games", "игр"}, Tags: []weight{{"gamedev", 0.5}}},
	{ID: "game_tools", Match: []pattern{"шейдер*", "shader*", "hlsl", "glsl", "spine", "fmod", "wwise"}, Tags: []weight{{"gamedev", 0.5}}},
	{ID: "embedded", Tier: 1, Match: []pattern{"embedded", "встраиваем*", "встроенн* по", "микроконтроллер*", "stm32", "openwrt", "firmware", "прошивк*", "fpga", "плис", "rtos", "робототехник*", "ros2", "ros", "linux kernel", "kernel developer", "ядр* linux", "драйвер*"}, Tags: []weight{{"embedded", 1}}},
	{ID: "techwriter", Tier: 2, Match: []pattern{"технически* писател*", "техписател*", "technical writer", "tech writer", "документировани*"}, Tags: []weight{{"docs", 1}}},
	{ID: "database", Tier: 2, Match: []pattern{"администратор* баз* данных", "администратор* бд", "администратор* субд", "dba", "database administrator", "database engineer", "разработчик* баз* данных", "разработчик* бд", "database developer", "pl sql", "pl pgsql", "plpgsql", "pgsql", "t sql", "transact sql", "sql разработчик*", "разработчик* sql", "oracle developer", "oracle разработчик*", "разработчик* oracle"}, Tags: []weight{{"database", 1}}},
	{ID: "lowcode", Match: []pattern{"low code", "лоукод*", "no code", "elma", "elma365", "elma 365", "pega", "pegasystems", "greendata", "creatio", "terrasoft", "bpmsoft", "mendix", "outsystems", "power apps", "comindware", "directum", "bpm платформ*", "абс", "rstyle", "rs bank", "цфт", "диасофт*"}, Tags: []weight{{"lowcode", 1}}},
	// ——— Стек и специализации (второй уровень дерева) ———
	{ID: "go", Match: []pattern{"go", "golang", "гошник*"}, Tags: []weight{{"backend/go", 1}}},
	{ID: "python", Match: []pattern{"python", "питон*", "django", "fastapi", "flask", "aiohttp"}, Tags: []weight{{"backend/python", 1}}},
	{ID: "java", Match: []pattern{"java", "spring", "spring boot", "джава"}, Tags: []weight{{"backend/java", 1}}},
	{ID: "kotlin", Match: []pattern{"kotlin", "котлин"}, Tags: []weight{{"backend/java", 0.6}, {"mobile/android", 0.6}}},
	{ID: "php", Match: []pattern{"php", "php5", "php7", "php8", "laravel", "symfony", "yii", "yii2", "битрикс*", "bitrix*", "1с битрикс*", "1c битрикс*", "wordpress"}, Tags: []weight{{"backend/php", 1}}},
	{ID: "node", Match: []pattern{"node js", "nodejs", "node", "nestjs", "nest js", "express js"}, Tags: []weight{{"backend/node", 1}}},
	{ID: "dotnet", Match: []pattern{".net", "c#", "с#", "asp.net", "dotnet", "net core", "asp.net core"}, Tags: []weight{{"backend/dotnet", 1}}},
	{ID: "cpp", Match: []pattern{"c++", "с++", "c c++", "cpp", "qt"}, Tags: []weight{{"backend/cpp", 1}}},
	{ID: "rust", Match: []pattern{"rust"}, Tags: []weight{{"backend/rust", 1}}},
	{ID: "ruby", Match: []pattern{"ruby", "rails", "ruby on rails", "ror"}, Tags: []weight{{"backend/ruby", 1}}},
	{ID: "scala", Match: []pattern{"scala", "akka"}, Tags: []weight{{"backend/scala", 1}}},
	{ID: "onec", Match: []pattern{re(`(?<![\p{L}\p{N}])1[сc](?![\p{L}\p{N}])(?![\s-]*(?:битрикс|bitrix))`), "1с erp", "1с предприятие"}, Tags: []weight{{"backend/onec", 1}}},
	{ID: "javascript", Match: []pattern{"javascript", "js", "typescript", "ts", "html", "css"}, Tags: []weight{{"frontend", 0.4}}},
	{ID: "react", Match: []pattern{re(`(?<![\p{L}\p{N}])react(?:js|\.js)?(?![\p{L}\p{N}])(?![\s-]*native)(?![\s-]*query)`), "next js", "nextjs", "next.js", "redux", "redux toolkit", "rtk query", "mobx", "zustand", "effector", "react query", "tanstack query", "jsx", "tsx", "create react app"}, Tags: []weight{{"frontend/react", 1}}},
	{ID: "vue", Match: []pattern{"vue", "vuejs", "vue js", "nuxt", "nuxtjs", "nuxt js", "pinia", "vuex"}, Tags: []weight{{"frontend/vue", 1}}},
	{ID: "angular", Match: []pattern{"angular", "angularjs", "rxjs"}, Tags: []weight{{"frontend/angular", 1}}},
	{ID: "ios", Attribute: "title", AttributeAs: []string{"mobile"}, Match: []pattern{"ios", "swift", "swiftui", "uikit", "objective c", "xcode", "cocoapods"}, Tags: []weight{{"mobile/ios", 1}}},
	{ID: "android", Attribute: "title", AttributeAs: []string{"mobile"}, Match: []pattern{"android", "андроид*", "jetpack compose", "android sdk"}, Tags: []weight{{"mobile/android", 1}}},
	{ID: "crossplatform", Attribute: "title", AttributeAs: []string{"mobile"}, Match: []pattern{"flutter", "dart", "react native", "кроссплатформ*", "cross platform", "kotlin multiplatform", "kmm", "kmp"}, Tags: []weight{{"mobile/crossplatform", 1}}},
	{ID: "qa_manual", Tier: 2, Match: []pattern{"ручн* тестировани*", "ручн* тестировщик*", "ручн* qa", "ручное", "ручной", "manual", "manual qa", "manual testing", "тест кейс*", "test case*", "чек лист*", "функциональн* тестировани*", "регрессионн* тестировани*", "баг репорт*", "bug report*", "exploratory testing", "исследовательск* тестировани*", "testrail", "test rail", "qase", "zephyr", "allure testops", "тестировщик* по", "тестировщик* программн* обеспечени*", "тестировщик* игр", "тестировщик* веб*"}, Tags: []weight{{"qa/manual", 1}}},
	// Инструменты ручного тестировщика, но и обычного разработчика: только слабый довод.
	{ID: "qa_manual_tools", Match: []pattern{"charles", "fiddler", "devtools", "dev tools", "postman"}, Tags: []weight{{"qa/manual", 0.3}}},
	{ID: "qa_auto", Tier: 2, Match: []pattern{"автотест*", "qa auto", "auto qa", "qa automation", re(`(?<![\p{L}\p{N}])auto(?=[\s\/-]*manual)`), re(`(?<=manual[\s\/-]*)auto(?![\p{L}\p{N}])`), "автоматизац* тестировани*", "автоматизирован* тестировани*", "автоматизатор*", "automation", "aqa", "sdet", "selenium", "playwright", "cypress", "pytest", "appium", "selenide", "allure", "нагрузочн* тестировани*", "load testing", "jmeter", "k6"}, Tags: []weight{{"qa/automation", 1}}},
	{ID: "system_analyst", Tier: 2, Match: []pattern{"системн* аналитик*", "system analyst", "системн* анализ*", "bpmn", "uml"}, Tags: []weight{{"analytics", 1}}},
	{ID: "business_analyst", Tier: 2, Match: []pattern{"бизнес аналитик*", "коммерческ* аналитик*", "business analyst", "бизнес анализ*", "финансов* аналитик*"}, Tags: []weight{{"analytics", 1}}},
	{ID: "product_analyst", Tier: 2, Match: []pattern{"аналитик* данных", "data analyst", "продуктов* аналитик*", "product analyst", "веб аналитик*", "a b тест*"}, Tags: []weight{{"analytics", 1}}},
	// BI — это аналитика, но в названии ещё и работа с данными: «Senior аналитик-разработчик BI».
	{ID: "bi", Tier: 2, Attribute: "title", AttributeAs: []string{"data"}, Match: []pattern{"bi", "bi аналитик*", "аналитик* bi", "bi разработчик*", "разработчик* bi", "bi developer", "bi analyst", "power bi", "tableau", "superset", "datalens", "qlik*", "qlikview", "qlik sense"}, Tags: []weight{{"analytics", 1}}},
	{ID: "data_engineering", Tier: 2, Attribute: "title", Match: []pattern{"data engineer", "data engineering", "инженер* данных", "dwh", "etl", "elt", "airflow", "spark", "pyspark", "hadoop", "greenplum", "dbt", "snowflake", "bigquery", "хранилищ* данных", "кхд", "корпоративн* хранилищ*"}, Tags: []weight{{"data", 1}}},
	{ID: "data_science", Tier: 2, Match: []pattern{"ml", "machine learning", "машинн* обучени*", "data scien*", "data scientist", "исследовани* данных", "nlp", "computer vision", "компьютерн* зрени*", "cv engineer", "cv", "нейросет*", "neural", "pytorch", "tensorflow", "deep learning", "mlops", "ml engineer", "ml инженер*", "ai/ml", "ml/ai", "рекомендательн* систем*", "scikit learn", "catboost"}, Tags: []weight{{"ai/ml", 1.2}}},
	// ——— AI: LLM-разработка, AI-интеграция и разработка с AI-инструментами ———
	// `attribute` — тег, который добавляется вторым к основному направлению, если
	// понятие есть в названии («title») или в названии и навыках («strong»):
	// «Fullstack-разработчик (внедрение ИИ)» → fullstack + ai/integration.
	{ID: "ai_role", Tier: 2, Match: []pattern{"ai engineer", "ai инженер*", "ии инженер*", "ai developer", "ai разработчик*", "ии разработчик*", "разработчик* ии", "разработчик* ии решени*", "разработчик* ai решени*", "ai специалист*", "специалист* по ии", "ai architect", "ai архитектор*", "ai solution* architect*", "ai solution* engineer*", "ai tech lead", "ai lead", "prompt engineer*", "промпт инженер*"}, Tags: []weight{{"ai", 1}}},
	{ID: "llm", Attribute: "strong", Pure: true, Match: []pattern{"llm*", "rag", "langchain", "langgraph", "llamaindex", "llama index", "ai agent*", "ai агент*", "ии агент*", "llm агент*", "agentic", "генеративн* ии", "generative ai", "genai", "gen ai", "gpt*", "fine tun*", "файнтюн*", "векторн* баз*", "vector db*", "vector database*", "mcp server*", "mcp сервер*", "model context protocol", "prompt engineering", "промптинг*", "transformers", "hugging face", "huggingface"}, Tags: []weight{{"ai/llm", 1}}},
	{ID: "ai_integration", Attribute: "strong", Pure: true, Match: []pattern{"внедрени* ии", "внедрени* ai", "внедрени* искусственн* интеллект*", "интеграци* ии", "интеграци* ai", "интеграци* llm", "ai integration", "ai автоматизац*", "ии автоматизац*", "автоматизац* с ии", "автоматизац* с помощью ии", "автоматизац* на базе ии", "ai automation", "чат бот*", "чатбот*", "chatbot*", "chat bot*", "ии помощник*", "ai помощник*", "ai ассистент*", "ии ассистент*", "ai assistant*", "openai api", "chatgpt api", "yandexgpt", "yandex gpt", "gigachat", "гигачат*"}, Tags: []weight{{"ai/integration", 1}}},
	{ID: "ai_assisted", Attribute: "strong", Pure: true, Match: []pattern{"ai first", "ai driven", "ai native", "ai assisted", "ai powered development", "вайбкод*", "вайб код*", "vibe cod*", "vibecod*", "cursor", "copilot", "github copilot", "claude code", "codex", "windsurf", "разработк* с ии", "разработк* с помощью ии"}, Tags: []weight{{"ai/assisted", 1}}},
	{ID: "ai", Match: []pattern{"ai", "ии", "ии решени*", "искусственн* интеллект*", "artificial intelligence"}, Tags: []weight{{"ai", 0.6}}},
	// ——— Признаки не-IT вакансии ———
	{ID: "sales", Match: []pattern{"продаж*", "sales", "b2b продаж*", "активн* продаж*", "назначени* встреч", "организаци* встреч", "клиентск* баз*", "business development", "развити* бизнес*", "account manager", "аккаунт менеджер*", "market manager", "маркет менеджер*", "sales manager", "менеджер* по продаж*", "sales representative"}, Tags: []weight{{NonIT, 1}}},
	{ID: "hr", Match: []pattern{"подбор* персонал*", "рекрутер*", "рекрутмент*", "recruiter", "hr", "hrbp", "hrg", "адаптаци* персонал*"}, Tags: []weight{{NonIT, 1}}},
	{ID: "marketing", Match: []pattern{"маркетинг*", "marketing", "маркетолог*", "smm", "pr менеджер*"}, Tags: []weight{{NonIT, 1}}},
	{ID: "logistics", Match: []pattern{"маркировк*", "честн* знак*", "склад*", "логист*", "закуп*", "запас*", "снабжени*"}, Tags: []weight{{NonIT, 1}}},
	{ID: "finance", Match: []pattern{"бухгалтер*", "accountant", "экономист*"}, Tags: []weight{{NonIT, 1}}},
	{ID: "production", Match: []pattern{"технолог", "технологи пищев*", "technologist", "производств*"}, Tags: []weight{{NonIT, 1}}},
}

const letter = `[\p{L}\p{N}]`

var escaper = strings.NewReplacer(
	`.`, `\.`, `+`, `\+`, `?`, `\?`, `^`, `\^`, `$`, `\$`, `{`, `\{`, `}`, `\}`,
	`(`, `\(`, `)`, `\)`, `|`, `\|`, `[`, `\[`, `]`, `\]`, `\`, `\\`, `/`, `\/`,
)

func compile(p pattern) *regexp2.Regexp {
	s := string(p)
	if expr, ok := strings.CutPrefix(s, rawPrefix); ok {
		return regexp2.MustCompile(expr, regexp2.IgnoreCase)
	}
	words := strings.Split(s, " ")
	for i, word := range words {
		parts := strings.Split(word, "*")
		for j, part := range parts {
			parts[j] = escaper.Replace(part)
		}
		words[i] = strings.Join(parts, `\p{L}*`)
	}
	body := strings.Join(words, `[\s\-/]*`)
	return regexp2.MustCompile(`(?<!`+letter+`)`+body+`(?!`+letter+`)`, regexp2.IgnoreCase)
}

var byID = map[string]*Concept{}

func init() {
	for _, c := range Concepts {
		for _, p := range c.Match {
			c.patterns = append(c.patterns, compile(p))
		}
		byID[c.ID] = c
	}
}
