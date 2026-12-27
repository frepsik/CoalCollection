package domain

import (
	"sync"
	"time"

	"github.com/google/uuid"
)

type Coal int

type Enterprise struct {
	coal       Coal
	mtx        sync.Mutex
	startedAt  time.Time
	finishedAt time.Time
	equipments map[EquipmentTypeName]*Equipment
	miners     map[uuid.UUID]*Miner
}

// Конструктор для структуры Enterprise
func NewEnterprise(equipmentTypes map[EquipmentTypeName]EquipmentType) *Enterprise {
	miners := make(map[uuid.UUID]*Miner)

	equipments := make(map[EquipmentTypeName]*Equipment, len(equipmentTypes))
	for equipmentTypeName, equipmentType := range equipmentTypes {
		equipments[equipmentTypeName] = NewEquipment(equipmentType)
	}

	return &Enterprise{
		equipments: equipments,
		miners:     miners,
	}
}

// Метод для добавления угля к общему балансу
func (e *Enterprise) AddCoal(amountCoal Coal) {
	e.mtx.Lock()
	e.coal += amountCoal
	e.mtx.Unlock()
}

// Метод для получения количества текущего угля
func (e *Enterprise) Coal() Coal {
	e.mtx.Lock()
	defer e.mtx.Unlock()

	return e.coal
}

// Добавил на всякий случай, вдруг потом захочу расширить логику, например, что-то параллельно будет запускаться вместе с пассивным получением угля в секунду
func (e *Enterprise) Start(at time.Time) {
	e.mtx.Lock()
	defer e.mtx.Unlock()

	e.startedAt = at
}

func (e *Enterprise) Finish(at time.Time) {
	e.mtx.Lock()
	defer e.mtx.Unlock()

	e.finishedAt = at
}

// Метод, на возвращение того, сколько по итогу отработало предприятие
func (e *Enterprise) workTime(now time.Time) time.Duration {

	//На случай, если захотим запросить время работы, во время выполнения самой игры
	if e.finishedAt.IsZero() {
		return now.Sub(e.startedAt)
	}
	return e.finishedAt.Sub(e.startedAt) //Sub - берёт от текущего времени и вычитает то, что передадим в аргументе
}

// Метод который будет собирать текущую информацию по работе предприятия, в последствии предполагаю надо дополнить
func (e *Enterprise) Status() EnterpriseStatus {
	e.mtx.Lock()

	coal := e.coal

	// Получаем equipments под вывод
	equipmentsResult := make([]EquipmentInfo, 0, len(e.equipments))
	for _, equipment := range e.equipments {
		equipmentsResult = append(equipmentsResult, newEquipmentInfo(*equipment))
	}

	// Собираем отдельный слайс с *Miner, чтобы напрямую не работать с map, и не создать deadlock
	minersList := make([]*Miner, 0, len(e.miners))
	for _, miner := range e.miners {
		minersList = append(minersList, miner)
	}

	workTime := e.workTime(time.Now())

	// Разблокируем до конца всей функции, чтобы отработало в две фазы, сначала Lock на элементы enterprise, потом Lock у самого Miner
	e.mtx.Unlock()

	minerResult := make([]MinerInfo, 0, len(minersList))
	for _, miner := range minersList {
		minerCurrentState := miner.currentState()
		minerResult = append(minerResult, miner.info(minerCurrentState))
	}

	return EnterpriseStatus{
		Coal:       coal,
		WorkTime:   workTime,
		Equipments: equipmentsResult,
		Miners:     minerResult,
	}
}

// Метод приобретения оборудования
func (e *Enterprise) BuyEquipment(equipmentTypeName EquipmentTypeName) error {
	e.mtx.Lock()
	defer e.mtx.Unlock()

	eq, ok := e.equipments[equipmentTypeName]
	if !ok {
		return ErrEquipmentNotFound
	}

	if eq.purchased {
		return ErrEquipmentAlreadyPurchased
	}

	if e.coal < eq.equipmentType.cost {
		return ErrEnterpriseNotEnoughCoal
	}

	e.coal -= eq.equipmentType.cost

	eq.purchased = true
	return nil
}

// Метод для получения приобретённого оборудования
func (e *Enterprise) EquipmentsPurchased() []EquipmentInfo {
	e.mtx.Lock()
	defer e.mtx.Unlock()

	result := make([]EquipmentInfo, 0, len(e.equipments))

	for _, equipment := range e.equipments {
		if equipment.purchased {
			result = append(result, newEquipmentInfo(*equipment))
		}
	}

	return result
}

// Метод для получения не приобретённого оборудования
func (e *Enterprise) EquipmentsNotPurchased() []EquipmentInfo {
	e.mtx.Lock()
	defer e.mtx.Unlock()

	result := make([]EquipmentInfo, 0, len(e.equipments))

	for _, equipment := range e.equipments {
		if !equipment.purchased {
			result = append(result, newEquipmentInfo(*equipment))
		}
	}

	return result
}

// Метод для проверки, приобретено ли всё оборудование
func (e *Enterprise) AllEquipmentPurchased() bool {
	e.mtx.Lock()
	defer e.mtx.Unlock()

	for _, equipment := range e.equipments {
		if !equipment.purchased {
			return false
		}
	}
	return true
}

// Метод для найма шахтёра
func (e *Enterprise) HireMiner(minerType MinerType) (*Miner, error) {
	e.mtx.Lock()
	defer e.mtx.Unlock()

	if e.coal < minerType.cost {
		return nil, ErrEnterpriseNotEnoughCoal
	}

	e.coal -= minerType.cost

	miner := newMiner(minerType)

	e.miners[miner.id] = miner

	return miner, nil
}

// Метод для безопасного получения списка шахтёров
// Если бы не этот метод, то был бы потенциально опасный момент, но сейчас проблемы нет. Вложенный вызов mtx, сначала блокируется один поток, потом внутри него, блокируется ещё один, есть такая вероятность,
// что данный момент потом забудется и mtx вызовется на в обратном порядке, тогда произойдёт deadlock, если это всё произойдёт одновременно
// Используется в ExhaustedMiners(), MinersByType(), AvailableMiners()
func (e *Enterprise) listMiners() []*Miner {
	e.mtx.Lock()
	defer e.mtx.Unlock()

	result := make([]*Miner, 0, len(e.miners))

	for _, miner := range e.miners {
		result = append(result, miner)
	}

	return result
}

// Метод для получения шахтёров определённого типа
func (e *Enterprise) MinersByType(minerTypeName MinerTypeName) []MinerInfo {
	miners := e.listMiners()

	result := make([]MinerInfo, 0, len(miners))

	for _, miner := range miners {
		if miner.isType(minerTypeName) {
			minerState := miner.currentState()
			result = append(result, miner.info(minerState))
		}
	}

	return result
}

// Метод для получения не работающих шахтёров
func (e *Enterprise) ExhaustedMiners() []MinerInfo {
	miners := e.listMiners()

	result := make([]MinerInfo, 0, len(miners))

	for _, miner := range miners {
		minerState := miner.currentState()

		if miner.isExhausted(minerState) {
			result = append(result, miner.info(minerState))
		}
	}

	return result
}

// Метод для получения работающих шахтёров
func (e *Enterprise) AvailableMiners() []MinerInfo {
	miners := e.listMiners()

	result := make([]MinerInfo, 0, len(miners))

	for _, miner := range miners {
		minerState := miner.currentState()
		if !(miner.isExhausted(minerState)) {
			result = append(result, miner.info(minerState))
		}
	}

	return result
}
