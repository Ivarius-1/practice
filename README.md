1) Сборка ./scripts/build_all.sh

2) Появится три бинарных файла controller/controller, agent/agent, payload/payload

3) Запуск агента 
  cd agent
 ./agent/agent --listen=:9001 (можно указать любой порт)

4) Запуск контроллера ./controller/controller --listen=:8080 --agents=localhost:9001,localhost:9003
указываем порты агентов

5) Проверка статусов http://localhost:8080/status

6) Запрашиваем реплики, например 3  
  curl -X POST -H "Content-Type: application/json" \
  -d '{"service":"demo","replicas":3}' \
  http://localhost:8080/scale

7) Статус после маштабирования curl http://localhost:8080/status | jq
