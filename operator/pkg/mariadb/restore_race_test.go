package mariadb

import (
	"context"
	"sync"
	"testing"
	"time"
)

// TestRestorer_ProgressChannel_NoRace проверяет отсутствие race condition
// при конкурентном доступе к progress channel
func TestRestorer_ProgressChannel_NoRace(t *testing.T) {
	// Создаем mock client (nil допустим для этого теста)
	restorer := &Restorer{
		client:         nil,
		enableProgress: false,
	}

	// Включаем прогресс
	progressChan := restorer.EnableProgress()

	var wg sync.WaitGroup

	// Горутина 1: читает из канала
	wg.Add(1)
	go func() {
		defer wg.Done()
		for range progressChan {
			// Просто читаем значения
		}
	}()

	// Горутина 2: пытается отправить прогресс
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			restorer.sendProgress(int64(i), time.Now(), "INSERT INTO test")
			time.Sleep(1 * time.Millisecond)
		}
	}()

	// Горутина 3: пытается отправить прогресс параллельно
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			restorer.sendProgress(int64(i), time.Now(), "CREATE TABLE test")
			time.Sleep(1 * time.Millisecond)
		}
	}()

	// Даем горутинам поработать
	time.Sleep(50 * time.Millisecond)

	// Закрываем канал
	restorer.closeProgressChannel()

	// Даем горутинам завершиться
	wg.Wait()

	// Если мы дошли до этой точки без паники, значит race condition нет
	t.Log("No race condition detected")
}

// TestRestorer_CloseProgressChannel_Multiple проверяет, что канал закрывается только один раз
func TestRestorer_CloseProgressChannel_Multiple(t *testing.T) {
	restorer := &Restorer{
		client:         nil,
		enableProgress: false,
	}

	// Включаем прогресс
	restorer.EnableProgress()

	var wg sync.WaitGroup

	// Запускаем несколько горутин, которые пытаются закрыть канал
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			restorer.closeProgressChannel()
		}()
	}

	wg.Wait()

	// Если нет паники "close of closed channel", тест пройден
	t.Log("Channel closed safely from multiple goroutines")
}

// TestRestorer_ContextCancellation проверяет корректное завершение при отмене контекста
func TestRestorer_ContextCancellation(t *testing.T) {
	// Этот тест демонстрирует правильное использование контекста
	// В реальном коде горутина должна завершиться при ctx.Done()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	restorer := &Restorer{
		client:         nil,
		enableProgress: false,
	}

	progressChan := restorer.EnableProgress()

	done := make(chan struct{})
	finished := make(chan struct{})

	// Эмулируем горутину из restoreCompressedDump
	go func() {
		defer close(finished)
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				// Отправляем прогресс
				restorer.sendProgress(1, time.Now(), "test")
			case <-ctx.Done():
				// Контекст отменен, завершаем горутину
				return
			case <-done:
				// Явное завершение
				return
			}
		}
	}()

	// Читаем из канала
	go func() {
		for range progressChan {
			// Читаем значения
		}
	}()

	// Работаем 50ms
	time.Sleep(50 * time.Millisecond)

	// Отменяем контекст
	cancel()

	// Ждем завершения горутины
	select {
	case <-finished:
		t.Log("Goroutine terminated correctly on context cancellation")
	case <-time.After(1 * time.Second):
		t.Fatal("Goroutine did not terminate after context cancellation")
	}

	// Закрываем ресурсы
	close(done)
	restorer.closeProgressChannel()
}

// TestRestorer_SendProgress_SafeAfterClose проверяет безопасность отправки после закрытия
func TestRestorer_SendProgress_SafeAfterClose(t *testing.T) {
	restorer := &Restorer{
		client:         nil,
		enableProgress: false,
	}

	// Включаем прогресс
	progressChan := restorer.EnableProgress()

	// Читаем из канала
	go func() {
		for range progressChan {
			// Просто читаем
		}
	}()

	// Отправляем несколько сообщений
	for i := 0; i < 10; i++ {
		restorer.sendProgress(int64(i), time.Now(), "test")
	}

	// Закрываем канал
	restorer.closeProgressChannel()

	// Пытаемся отправить после закрытия - не должно быть паники
	for i := 0; i < 10; i++ {
		restorer.sendProgress(int64(i), time.Now(), "test after close")
	}

	t.Log("Sending after close is safe")
}
