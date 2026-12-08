#include <stdint.h>
#include <stdio.h>

extern int add(int, int);
extern int sum(int);
extern uint8_t add_u8(uint8_t, uint8_t);
extern uint16_t add_u16(uint16_t, uint16_t);
extern int get_global_data(void);
extern int get_global_bss(void);

int main(void) {
	printf("%d %d %u %u %d %d\n", add(4, 5), sum(5), add_u8(200, 20),
		add_u16(60000, 1000), get_global_data(), get_global_bss());
	return 0;
}
