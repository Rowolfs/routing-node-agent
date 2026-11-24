# Fallback на другой балансировщик

Пользователь выбирает существующий балансировщик в обычном поле fallback и сохраняет форму. Ручные outbound, входы, порты или правила не требуются. В карточке показывается имя целевой группы; входящие fallback-ссылки защищают её от удаления. Self target не предлагается, циклы любой длины отклоняются Backend и повторно Agent. При ошибке формы прежняя настройка сохраняется.

API BalancerChange/Item: fallback_balancer — имя группы той же RunNode. Он взаимоисключающий с fallback_tag. Новый target должен существовать и не быть PROBE. fallback_references в Item — число групп, ссылающихся на target. Старые Agent защищены capability flag balancer_fallback_ready в Report: Backend не примет logical fallback до обновления агента. Обычные outbound fallbacks совместимы с прежним поведением.

В encrypted routing:<node> логический target хранится как служебное поле backyardFallbackBalancer внутри определения группы. Это metadata Backyard, а не поле Xray. Compiler удаляет metadata перед сериализацией runtime JSON, генерирует deterministic loopback outbound BYR_FB_<hash> и правило по виртуальному inboundTag BYR_FBI_<hash>, направляющее поток в target balancer. Реальный inbound или сетевой listener не создаётся. Правила dispatch стоят после защищённых API/probe правил, перед пользовательскими catch-all. Prefix служебных handler запрещён в selectors обычных групп, чтобы исключить косвенный повторный выбор перехода.

В Xray fallbackTag по-прежнему содержит только outbound tag. Повторный dispatch выполняет штатный protocol loopback с сохранением destination. Механизм срабатывает, когда стратегия не выбрала цель; он не является повтором любого TCP-запроса после ошибки соединения. Восстановление доступности определяется observatory и стратегией.

Agent сохраняет receipt tag/hash в routing.json до AddOutbound, сверяет runtime hash и не присваивает существующие неизвестные handlers, даже с совпадающим hash. Политика применяется только после подготовки новых переходов. Старые переходы удаляются после подтверждения нового routing, только при совпадении собственного receipt/hash и отсутствии override-ссылок. При RPC/IO ошибках receipts сохраняются для безопасного retry. После restart Agent/core переходы восстанавливаются из desired graph и журнала. После смены fallback на DIRECT/BLOCK/Host или удаления исходной группы obsolete переходы очищаются.

Служебные объекты не появляются отдельными группами или карточками. Они видны в диагностическом рабочем JSON, поскольку реально участвуют в runtime; effective view включает проверенные loopback configs и не дублирует их, если они встречаются в base JSON. Обычный raw Node JSON остаётся исходным.

Нативный тест на установленном Xray проверяет A -> B, смену A -> C, полный A -> B -> C, запрет цикла с сохранением старого маршрута, ownership conflict, agent/core restart, отсутствие новых ingress и очистку handler. SQL проверяет граф/ссылки/rollback и capability gate. Chromium проверяет выбор группы в форме, wire payload, защиту удаления target и сообщение об ошибке цикла без закрытия формы.

Откат к Agent без поддержки logical fallback требует согласованного восстановления прежних DB, agent state и images из backup. Старый compiler не умеет восстанавливать такой граф. Сам rollout сохраняет прежние определения и не создаёт цепочки автоматически.
